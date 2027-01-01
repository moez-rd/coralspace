package sql

import (
	"encoding/json"

	"github.com/apache/arrow-go/v18/arrow"
)

type rowList struct {
	limit int
	count int
	text  []byte
}

func (l *rowList) add(batch arrow.RecordBatch) Limit {
	columns := make([]encoder, batch.NumCols())
	for i, column := range batch.Columns() {
		columns[i] = encoderOf(column)
	}
	for row := range int(batch.NumRows()) {
		if l.count == l.limit {
			return RowLimit
		}
		before := len(l.text)
		l.text = append(l.text, ",["...)
		for i, encode := range columns {
			if i > 0 {
				l.text = append(l.text, ',')
			}
			l.text = encode(l.text, row)
		}
		l.text = append(l.text, ']')
		if len(l.text) > maxBytes {
			l.text = l.text[:before]
			return ByteLimit
		}
		l.count++
	}
	return ""
}

func (l *rowList) json() json.RawMessage {
	if l.count == 0 {
		return json.RawMessage("[]")
	}
	// In place of the comma before the first row.
	l.text[0] = '['
	return append(l.text, ']')
}
