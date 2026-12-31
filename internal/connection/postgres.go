package connection

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/moez-rd/coralspace/internal/egress"
)

const (
	noTLS      = "disable"
	anyServer  = "require"
	verifyCA   = "verify-ca"
	verifyFull = "verify-full"

	// More than any message that signing in and SELECT 1 bring.
	maxMessage = 1 << 20
)

type Postgres struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Database string `json:"database"`
	User     string `json:"user"`
	SSLMode  string `json:"sslmode"`
	// Certificates in PEM. Empty with verify-full for the CAs that the system trusts.
	CA string `json:"ca,omitempty"`
}

func (p Postgres) Kind() Kind { return PostgresKind }

func (p Postgres) complete() (Fields, error) {
	if p.Port == 0 {
		p.Port = 5432
	}
	if p.SSLMode == "" {
		p.SSLMode = anyServer
	}
	for field, value := range map[string]string{"postgres.database": p.Database, "postgres.user": p.User} {
		if strings.ContainsFunc(value, unicode.IsControl) {
			return nil, &RefusedError{field, "a name holds no control characters"}
		}
	}
	verifies := p.SSLMode == verifyCA || p.SSLMode == verifyFull
	switch {
	case p.CA != "" && !verifies:
		return nil, &RefusedError{"postgres.ca", "only verify-ca and verify-full take a CA"}
	case p.CA == "" && p.SSLMode == verifyCA:
		return nil, &RefusedError{"postgres.ca", "verify-ca needs the CA that signed the server's certificate"}
	case p.CA != "":
		if p.CA = certificates(p.CA); p.CA == "" {
			return nil, &RefusedError{"postgres.ca", "this is no certificate in PEM"}
		}
	}
	return p, nil
}

// Leaves out all but the certificates: members see the CA, and a private key may have been pasted with it.
func certificates(text string) string {
	var found strings.Builder
	for rest := []byte(text); ; {
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			return found.String()
		}
		if _, err := x509.ParseCertificate(block.Bytes); block.Type == "CERTIFICATE" && err == nil {
			found.Write(pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: block.Bytes}))
		}
	}
}

func (p Postgres) sameAddress(others Fields) bool {
	saved, ok := others.(Postgres)
	return ok && p.Host == saved.Host && p.Port == saved.Port && p.Database == saved.Database && p.User == saved.User
}

func (p Postgres) check(ctx context.Context, guard *egress.Guard, password string) error {
	if password == "" {
		return &RefusedError{"secret", "a PostgreSQL connection needs a password"}
	}
	// pgx takes only a configuration that it parsed, and parsing reads PG* variables of serve. Every setting that decides
	// where the password goes is set below.
	config, err := pgconn.ParseConfig("sslmode=disable")
	if err != nil {
		return fmt.Errorf("configure the check: %w", err)
	}
	config.Host, config.Port = p.Host, uint16(p.Port)
	config.Database, config.User, config.Password = p.Database, p.User, password
	config.TLSConfig, config.Fallbacks = p.tls(), nil
	config.RuntimeParams = map[string]string{"application_name": "coralspace"}
	config.MaxProtocolMessageBodyLen = maxMessage
	// The guard resolves the name itself.
	config.LookupFunc = func(_ context.Context, host string) ([]string, error) { return []string{host}, nil }
	config.DialFunc = guard.DialContext

	server, err := pgconn.ConnectConfig(ctx, config)
	if err != nil {
		return p.refusal(ctx, err)
	}
	defer func() { _ = server.Close(ctx) }()
	if _, err := server.Exec(ctx, "SELECT 1").ReadAll(); err != nil {
		return p.refusal(ctx, err)
	}
	return nil
}

func (p Postgres) tls() *tls.Config {
	if p.SSLMode == noTLS {
		return nil
	}
	config := &tls.Config{ServerName: p.Host}
	if p.CA != "" {
		config.RootCAs = x509.NewCertPool()
		config.RootCAs.AppendCertsFromPEM([]byte(p.CA))
	}
	if p.SSLMode == verifyFull {
		return config
	}
	config.InsecureSkipVerify = true
	if p.SSLMode == verifyCA {
		// Go checks a certificate's CA only together with its host.
		config.VerifyConnection = func(server tls.ConnectionState) error {
			between := x509.NewCertPool()
			for _, one := range server.PeerCertificates[1:] {
				between.AddCert(one)
			}
			_, err := server.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: config.RootCAs, Intermediates: between})
			if err != nil {
				return &tls.CertificateVerificationError{UnverifiedCertificates: server.PeerCertificates, Err: err}
			}
			return nil
		}
	}
	return config
}

func (p Postgres) refusal(ctx context.Context, err error) error {
	if refused, ok := errors.AsType[*pgconn.PgError](err); ok {
		const noSuchDatabase = "3D000"
		field := ""
		if refused.Code == noSuchDatabase {
			field = "postgres.database"
		}
		return &RefusedError{field, "the server refused: " + refused.Message}
	}
	if strings.Contains(err.Error(), "server refused TLS connection") {
		return &RefusedError{"postgres.sslmode", "the server takes no TLS; only disable connects without it"}
	}
	if failed, ok := errors.AsType[*pgconn.ConnectError](err); ok {
		err = failed.Unwrap()
	}
	return notReached(ctx, err, "postgres.host", p.Host)
}
