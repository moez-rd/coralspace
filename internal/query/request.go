package query

// The body of POST /query. The user's token is in its Authorization header.
//
// The answer is a stream of Arrow IPC. What fails before its first rows is a status with the reason as text, and what
// fails later the same two in trailers. Whoever closes the connection ends the query.
//
// 403 is a statement that may not run, 400 a fault of the SQL, 503 no place for it in time, 504 its time limit.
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

const (
	StatusTrailer = "Query-Status"
	ErrorTrailer  = "Query-Error"
)
