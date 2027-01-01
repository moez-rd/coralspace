package query

// The body of POST /query. The user's token is in its Authorization header.
//
// The answer is a stream of Arrow IPC. What fails before its first rows is a status with the reason as text, and what
// fails later a trailer, ErrorTrailer. Whoever closes the connection ends the query.
type Request struct {
	// Names the query in the log.
	ID               string `json:"id"`
	SQL              string `json:"sql"`
	TimeLimitSeconds int    `json:"time_limit_seconds"`
	// What the SQL can name.
	Catalogs []Catalog `json:"catalogs"`
}

type Catalog struct {
	Name      string `json:"name"`
	Warehouse string `json:"warehouse"`
	Bucket    string `json:"bucket"`
}

const ErrorTrailer = "Query-Error"
