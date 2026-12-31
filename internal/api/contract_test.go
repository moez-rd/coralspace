package api_test

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/pb33f/libopenapi"
	validator "github.com/pb33f/libopenapi-validator"
	"github.com/pb33f/libopenapi-validator/errors"
)

//go:embed testdata/iceberg-1.12.0-rest-catalog-open-api.yaml
var icebergDocument string

type contract struct {
	mu        sync.Mutex
	validator validator.Validator
}

var icebergContract = sync.OnceValue(func() *contract {
	document, err := libopenapi.NewDocument([]byte(withoutNullable(icebergDocument)))
	if err != nil {
		panic(err)
	}
	validator, errs := validator.NewValidator(document)
	if len(errs) > 0 {
		panic(errs[0])
	}
	return &contract{validator: validator}
})

// Iceberg's document says that it is OpenAPI 3.1, but uses the keyword `nullable` of 3.0, which the validator refuses.
func withoutNullable(document string) string {
	var lines []string
	for line := range strings.Lines(document) {
		indent, keyword := line[:len(line)-len(strings.TrimLeft(line, " "))], strings.TrimSpace(line)
		switch keyword {
		case "nullable: true":
			for i := len(lines) - 1; strings.HasPrefix(lines[i], indent); i-- {
				if name, ok := strings.CutPrefix(lines[i], indent+"type: "); ok {
					lines[i] = indent + "type: [" + strings.TrimSpace(name) + ", \"null\"]\n"
					break
				}
			}
		case "nullable: false":
		default:
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "")
}

// What breaks Iceberg's document in a request and its answer.
func (c *contract) breaches(req *http.Request, sent []byte, status int, header http.Header, answered []byte) []string {
	// The document has no path for a request that serve says it does not serve.
	if status == http.StatusNotAcceptable {
		return nil
	}
	req = req.Clone(req.Context())
	req.URL.Path = strings.TrimPrefix(req.URL.Path, "/iceberg")
	// PyIceberg writes booleans as Python does.
	req.URL.RawQuery = strings.NewReplacer("=True", "=true", "=False", "=false").Replace(req.URL.RawQuery)
	req.Body = io.NopCloser(bytes.NewReader(withoutNulls(sent)))
	res := &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(bytes.NewReader(answered)), Request: req}

	c.mu.Lock()
	defer c.mu.Unlock()
	_, found := c.validator.ValidateHttpResponse(req, res)
	// A test may send a wrong request to see it refused.
	if status != http.StatusBadRequest && status != http.StatusUnauthorized {
		_, inRequest := c.validator.ValidateHttpRequestSync(req)
		found = append(found, inRequest...)
	}
	breaches := make([]string, len(found))
	for i, one := range found {
		breaches[i] = breach(one)
	}
	return breaches
}

// Spark sends null for a field that it leaves out, which the document does not allow.
func withoutNulls(sent []byte) []byte {
	var fields map[string]json.RawMessage
	if json.Unmarshal(sent, &fields) != nil {
		return sent
	}
	maps.DeleteFunc(fields, func(_ string, value json.RawMessage) bool { return string(value) == "null" })
	without, err := json.Marshal(fields)
	if err != nil {
		return sent
	}
	return without
}

func breach(found *errors.ValidationError) string {
	text := found.Message + ": " + found.Reason
	for _, detail := range found.SchemaValidationErrors {
		text += fmt.Sprintf(" [%s: %s]", detail.FieldPath, detail.Reason)
	}
	return text
}

// Checks each request to the Iceberg REST catalog, and its answer, in every test.
func checkContract(t *testing.T, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/iceberg/") {
			next.ServeHTTP(w, r)
			return
		}
		sent, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		r.Body = io.NopCloser(bytes.NewReader(sent))
		recorder := httptest.NewRecorder()
		next.ServeHTTP(recorder, r)
		answered := recorder.Body.Bytes()
		if r.Method == http.MethodHead {
			// The server of net/http drops it too.
			answered = nil
		}
		for _, breach := range icebergContract().breaches(r, sent, recorder.Code, recorder.Header(), answered) {
			t.Errorf("%s %s = %d %s breaks Iceberg's OpenAPI document: %s", r.Method, r.URL, recorder.Code, answered, breach)
		}
		for name, values := range recorder.Header() {
			w.Header()[name] = values
		}
		w.WriteHeader(recorder.Code)
		_, _ = w.Write(answered)
	})
}

func TestContractCheckFindsPlantedErrors(t *testing.T) {
	const (
		config = "/iceberg/v1/config?warehouse=sales/lake"
		table  = "/iceberg/v1/1/namespaces/raw/tables/orders"
		loaded = `{"metadata":{"format-version":2,"table-uuid":"9c12d441-03fe-4693-9a96-a0705ddf69c1"}}`
	)
	for name, test := range map[string]struct {
		method, target, sent string
		status               int
		answered             string
		// Empty for a request and an answer that keep to the document.
		want string
	}{
		"good config":                     {"GET", config, "", 200, `{"defaults":{},"overrides":{"prefix":"1"},"endpoints":["GET /v1/config"]}`, ""},
		"config without overrides":        {"GET", config, "", 200, `{"defaults":{}}`, "overrides"},
		"config with null for defaults":   {"GET", config, "", 200, `{"defaults":null,"overrides":{}}`, "defaults"},
		"config with a number":            {"GET", config, "", 200, `{"defaults":{"clients":4},"overrides":{}}`, "string"},
		"good error":                      {"GET", config, "", 404, `{"error":{"message":"none","type":"NoSuchWarehouseException","code":404}}`, ""},
		"error without its type":          {"GET", config, "", 404, `{"error":{"message":"none","code":404}}`, "type"},
		"error outside its wrapper":       {"GET", config, "", 401, `{"message":"no","type":"NotAuthorizedException","code":401}`, "error"},
		"answer that is not JSON":         {"GET", config, "", 404, `404 page not found`, "cannot be decoded"},
		"path that is not in it":          {"GET", "/iceberg/v1/configuration", "", 200, `{}`, "not found"},
		"good table":                      {"GET", table, "", 200, loaded, ""},
		"table with a text for a number":  {"GET", table, "", 200, strings.Replace(loaded, "2,", `"2",`, 1), "format-version"},
		"good commit":                     {"POST", table, `{"requirements":[],"updates":[{"action":"set-properties","updates":{"k":"v"}}]}`, 409, `{"error":{"message":"no","type":"CommitFailedException","code":409}}`, ""},
		"commit with an unknown update":   {"POST", table, `{"requirements":[],"updates":[{"action":"make-coffee"}]}`, 409, `{"error":{"message":"no","type":"CommitFailedException","code":409}}`, "value must be"},
		"refused commit may be wrong too": {"POST", table, `{"updates":1}`, 400, `{"error":{"message":"no","type":"BadRequestException","code":400}}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(test.method, test.target, nil)
			req.Header.Set("Authorization", "Bearer token")
			if test.sent != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			header := http.Header{"Content-Type": {"application/json"}}
			breaches := icebergContract().breaches(req, []byte(test.sent), test.status, header, []byte(test.answered))
			got := strings.Join(breaches, "\n")
			t.Log(got)
			if (test.want == "") != (got == "") || !strings.Contains(got, test.want) {
				t.Errorf("found %q, want %q", got, test.want)
			}
		})
	}
}
