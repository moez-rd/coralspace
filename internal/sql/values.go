package sql

import (
	"encoding/binary"
	"encoding/json/jsontext"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/extensions"
)

// Appends the value of a row as JSON. What a number of JavaScript would change goes as text, written as DuckDB does.
type encoder func(to []byte, row int) []byte

const (
	largestExact = 1<<53 - 1
	extensionKey = "ARROW:extension:name"
)

func encoderOf(column arrow.Array) encoder {
	value := valuesOf(column)
	return func(to []byte, row int) []byte {
		if column.IsNull(row) {
			return append(to, "null"...)
		}
		return value(to, row)
	}
}

func valuesOf(column arrow.Array) encoder {
	switch column := column.(type) {
	case *array.Null:
		return func(to []byte, _ int) []byte { return append(to, "null"...) }
	case *array.Boolean:
		return func(to []byte, row int) []byte { return strconv.AppendBool(to, column.Value(row)) }
	case *extensions.Bool8Array:
		return func(to []byte, row int) []byte { return strconv.AppendBool(to, column.Value(row)) }
	case *array.Int8:
		return func(to []byte, row int) []byte { return strconv.AppendInt(to, int64(column.Value(row)), 10) }
	case *array.Int16:
		return func(to []byte, row int) []byte { return strconv.AppendInt(to, int64(column.Value(row)), 10) }
	case *array.Int32:
		return func(to []byte, row int) []byte { return strconv.AppendInt(to, int64(column.Value(row)), 10) }
	case *array.Int64:
		return func(to []byte, row int) []byte { return appendInteger(to, big.NewInt(column.Value(row))) }
	case *array.Uint8:
		return func(to []byte, row int) []byte { return strconv.AppendUint(to, uint64(column.Value(row)), 10) }
	case *array.Uint16:
		return func(to []byte, row int) []byte { return strconv.AppendUint(to, uint64(column.Value(row)), 10) }
	case *array.Uint32:
		return func(to []byte, row int) []byte { return strconv.AppendUint(to, uint64(column.Value(row)), 10) }
	case *array.Uint64:
		return func(to []byte, row int) []byte {
			return appendInteger(to, new(big.Int).SetUint64(column.Value(row)))
		}
	case *array.Float32:
		return func(to []byte, row int) []byte { return appendFloat(to, float64(column.Value(row)), 32) }
	case *array.Float64:
		return func(to []byte, row int) []byte { return appendFloat(to, column.Value(row), 64) }
	case *array.Decimal128:
		scale := column.DataType().(*arrow.Decimal128Type).Scale
		return text(func(row int) string { return column.Value(row).ToString(scale) })
	case *array.Date32:
		return text(func(row int) string { return date(int64(column.Value(row))) })
	case *array.Time64:
		perSecond := unitsPerSecond(column.DataType().(*arrow.Time64Type).Unit)
		return text(func(row int) string { return clock(int64(column.Value(row)), perSecond) })
	case *array.Timestamp:
		of := column.DataType().(*arrow.TimestampType)
		return text(func(row int) string { return timestamp(int64(column.Value(row)), of) })
	case *array.MonthDayNanoInterval:
		return text(func(row int) string { return interval(column.Value(row)) })
	case *extensions.UUIDArray:
		return text(func(row int) string { return column.Value(row).String() })
	case *extensions.JSONArray:
		return text(func(row int) string { return string(column.ValueBytes(row)) })
	case *extensions.OpaqueArray:
		return opaqueValues(column)
	case *extensions.VariantArray:
		return text(column.ValueStr)
	case array.ExtensionArray:
		return valuesOf(column.Storage())
	case array.StringLike:
		return text(column.Value)
	case *array.Binary:
		return text(func(row int) string { return blob(column.Value(row)) })
	case *array.Dictionary:
		values := encoderOf(column.Dictionary())
		return func(to []byte, row int) []byte { return values(to, column.GetValueIndex(row)) }
	case *array.Map:
		return mapValues(column)
	case array.ListLike:
		values := encoderOf(column.ListValues())
		return func(to []byte, row int) []byte {
			to = append(to, '[')
			from, end := column.ValueOffsets(row)
			for i := from; i < end; i++ {
				if i > from {
					to = append(to, ',')
				}
				to = values(to, int(i))
			}
			return append(to, ']')
		}
	case *array.Struct:
		return structValues(column)
	case array.Union:
		fields := make([]encoder, column.NumFields())
		for i := range fields {
			fields[i] = encoderOf(column.Field(i))
		}
		return func(to []byte, row int) []byte { return fields[column.ChildID(row)](to, row) }
	}
	return text(column.ValueStr)
}

func text(of func(row int) string) encoder {
	return func(to []byte, row int) []byte { return quote(to, of(row)) }
}

func quote(to []byte, value string) []byte {
	// The error is that of text that is not UTF-8, which it mends.
	to, _ = jsontext.AppendQuote(to, value)
	return to
}

func appendInteger(to []byte, value *big.Int) []byte {
	if value.IsInt64() && value.Int64() >= -largestExact && value.Int64() <= largestExact {
		return value.Append(to, 10)
	}
	return append(value.Append(append(to, '"'), 10), '"')
}

func appendFloat(to []byte, value float64, bits int) []byte {
	switch {
	case math.IsNaN(value):
		return append(to, `"nan"`...)
	case math.IsInf(value, 1):
		return append(to, `"inf"`...)
	case math.IsInf(value, -1):
		return append(to, `"-inf"`...)
	}
	return strconv.AppendFloat(to, value, 'g', -1, bits)
}

func mapValues(column *array.Map) encoder {
	keys, items := encoderOf(column.Keys()), encoderOf(column.Items())
	return func(to []byte, row int) []byte {
		to = append(to, '{')
		from, end := column.ValueOffsets(row)
		for i := from; i < end; i++ {
			if i > from {
				to = append(to, ',')
			}
			key := keys(nil, int(i))
			if key[0] != '"' {
				key = quote(nil, string(key))
			}
			to = items(append(append(to, key...), ':'), int(i))
		}
		return append(to, '}')
	}
}

func structValues(column *array.Struct) encoder {
	fields := make([]encoder, column.NumField())
	names := make([][]byte, len(fields))
	for i := range fields {
		fields[i] = encoderOf(column.Field(i))
		names[i] = append(quote(nil, column.DataType().(*arrow.StructType).Field(i).Name), ':')
	}
	return func(to []byte, row int) []byte {
		to = append(to, '{')
		for i, encode := range fields {
			if i > 0 {
				to = append(to, ',')
			}
			to = encode(append(to, names[i]...), row)
		}
		return append(to, '}')
	}
}

// Types of DuckDB that Arrow has not, in the bytes that DuckDB keeps them in.
func opaqueValues(column *extensions.OpaqueArray) encoder {
	var bytes func(row int) []byte
	switch storage := column.Storage().(type) {
	case *array.FixedSizeBinary:
		bytes = storage.Value
	case *array.Binary:
		bytes = storage.Value
	default:
		return text(column.ValueStr)
	}
	switch column.DataType().(*extensions.OpaqueType).TypeName {
	case "hugeint", "uhugeint":
		signed := column.DataType().(*extensions.OpaqueType).TypeName == "hugeint"
		return func(to []byte, row int) []byte {
			littleEndian := slices.Clone(bytes(row))
			slices.Reverse(littleEndian)
			value := new(big.Int).SetBytes(littleEndian)
			if signed && value.Bit(127) == 1 {
				value.Sub(value, new(big.Int).Lsh(big.NewInt(1), 128))
			}
			return appendInteger(to, value)
		}
	case "bignum":
		return func(to []byte, row int) []byte { return appendInteger(to, bignum(bytes(row))) }
	case "time_tz":
		return text(func(row int) string { return clockWithOffset(binary.LittleEndian.Uint64(bytes(row))) })
	case "bit":
		return text(func(row int) string { return bits(bytes(row)) })
	}
	return text(func(row int) string { return blob(bytes(row)) })
}

// Three bytes with the length, the first bit set if it is not negative, then the digits. Of a negative one, every bit is
// turned around.
func bignum(stored []byte) *big.Int {
	digits := slices.Clone(stored[3:])
	if stored[0]&0x80 != 0 {
		return new(big.Int).SetBytes(digits)
	}
	for i := range digits {
		digits[i] = ^digits[i]
	}
	value := new(big.Int).SetBytes(digits)
	return value.Neg(value)
}

// The first byte says how many bits after it do not count.
func bits(stored []byte) string {
	var all strings.Builder
	for _, one := range stored[1:] {
		fmt.Fprintf(&all, "%08b", one)
	}
	return all.String()[stored[0]:]
}

func blob(value []byte) string {
	var written strings.Builder
	for _, one := range value {
		if one >= ' ' && one <= '~' && one != '\\' && one != '\'' && one != '"' {
			written.WriteByte(one)
		} else {
			fmt.Fprintf(&written, `\x%02X`, one)
		}
	}
	return written.String()
}

func unitsPerSecond(unit arrow.TimeUnit) int64 { return int64(time.Second / unit.Multiplier()) }

func date(days int64) string {
	switch days {
	case math.MaxInt32:
		return "infinity"
	case -math.MaxInt32:
		return "-infinity"
	}
	return dateOf(time.Unix(days*24*60*60, 0))
}

func dateOf(at time.Time) string {
	year, month, day := at.UTC().Date()
	if year <= 0 {
		return fmt.Sprintf("%04d-%02d-%02d (BC)", 1-year, month, day)
	}
	return fmt.Sprintf("%04d-%02d-%02d", year, month, day)
}

func clock(units, perSecond int64) string {
	seconds, rest := units/perSecond, units%perSecond
	written := fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	if rest == 0 {
		return written
	}
	digits := len(strconv.FormatInt(perSecond, 10)) - 1
	return written + "." + strings.TrimRight(fmt.Sprintf("%0*d", digits, rest), "0")
}

func timestamp(units int64, of *arrow.TimestampType) string {
	switch units {
	case math.MaxInt64:
		return "infinity"
	case -math.MaxInt64:
		return "-infinity"
	}
	perSecond := unitsPerSecond(of.Unit)
	const day = 24 * 60 * 60
	inDay := units % (day * perSecond)
	if inDay < 0 {
		inDay += day * perSecond
	}
	written := dateOf(time.Unix((units-inDay)/perSecond, 0)) + " " + clock(inDay, perSecond)
	if of.TimeZone != "" {
		written += "+00:00"
	}
	return written
}

// The lower 24 bits are how far the offset is below the largest one, in seconds. The rest is the time in microseconds.
func clockWithOffset(stored uint64) string {
	const largest = 16*60*60 - 1
	offset, sign := largest-int64(stored&(1<<24-1)), "+"
	if offset < 0 {
		offset, sign = -offset, "-"
	}
	written := fmt.Sprintf("%s%s%02d:%02d", clock(int64(stored>>24), 1_000_000), sign, offset/3600, offset/60%60)
	if seconds := offset % 60; seconds > 0 {
		written += fmt.Sprintf(":%02d", seconds)
	}
	return written
}

func interval(of arrow.MonthDayNanoInterval) string {
	var parts []string
	for _, part := range []struct {
		count int32
		unit  string
	}{{of.Months / 12, "year"}, {of.Months % 12, "month"}, {of.Days, "day"}} {
		switch part.count {
		case 0:
		case 1, -1:
			parts = append(parts, fmt.Sprintf("%d %s", part.count, part.unit))
		default:
			parts = append(parts, fmt.Sprintf("%d %ss", part.count, part.unit))
		}
	}
	if nanoseconds := of.Nanoseconds; nanoseconds < 0 {
		parts = append(parts, "-"+clock(-nanoseconds, int64(time.Second)))
	} else if nanoseconds > 0 || len(parts) == 0 {
		parts = append(parts, clock(nanoseconds, int64(time.Second)))
	}
	return strings.Join(parts, " ")
}

// The type as SQL names it.
func typeOf(field arrow.Field) string {
	// Arrow knows the type of an extension only if a package of this program has registered it.
	name, _ := field.Metadata.GetValue(extensionKey)
	if of, ok := field.Type.(arrow.ExtensionType); ok {
		name = of.ExtensionName()
	}
	if name == "geoarrow.wkb" {
		return "GEOMETRY"
	}
	switch of := field.Type.(type) {
	case *arrow.NullType:
		return `"NULL"`
	case *arrow.BooleanType, *extensions.Bool8Type:
		return "BOOLEAN"
	case *arrow.Int8Type:
		return "TINYINT"
	case *arrow.Int16Type:
		return "SMALLINT"
	case *arrow.Int32Type:
		return "INTEGER"
	case *arrow.Int64Type:
		return "BIGINT"
	case *arrow.Uint8Type:
		return "UTINYINT"
	case *arrow.Uint16Type:
		return "USMALLINT"
	case *arrow.Uint32Type:
		return "UINTEGER"
	case *arrow.Uint64Type:
		return "UBIGINT"
	case *arrow.Float32Type:
		return "FLOAT"
	case *arrow.Float64Type:
		return "DOUBLE"
	case *arrow.Decimal128Type:
		return fmt.Sprintf("DECIMAL(%d,%d)", of.Precision, of.Scale)
	case *arrow.StringType:
		return "VARCHAR"
	case *arrow.BinaryType:
		return "BLOB"
	case *arrow.Date32Type:
		return "DATE"
	case *arrow.Time64Type:
		if of.Unit == arrow.Nanosecond {
			return "TIME_NS"
		}
		return "TIME"
	case *arrow.TimestampType:
		name := map[arrow.TimeUnit]string{arrow.Second: "TIMESTAMP_S", arrow.Millisecond: "TIMESTAMP_MS", arrow.Microsecond: "TIMESTAMP", arrow.Nanosecond: "TIMESTAMP_NS"}[of.Unit]
		if of.TimeZone != "" {
			name = strings.Replace(name+" WITH TIME ZONE", "TIMESTAMP_NS WITH TIME ZONE", "TIMESTAMPTZ_NS", 1)
		}
		return name
	case *arrow.MonthDayNanoIntervalType:
		return "INTERVAL"
	case *extensions.UUIDType:
		return "UUID"
	case *extensions.JSONType:
		return "JSON"
	case *extensions.VariantType:
		return "VARIANT"
	case *extensions.OpaqueType:
		if of.TypeName == "time_tz" {
			return "TIME WITH TIME ZONE"
		}
		return strings.ToUpper(of.TypeName)
	case *arrow.DictionaryType:
		return "ENUM"
	case *arrow.MapType:
		return "MAP(" + typeOf(of.KeyField()) + ", " + typeOf(of.ItemField()) + ")"
	case *arrow.FixedSizeListType:
		return fmt.Sprintf("%s[%d]", typeOf(of.ElemField()), of.Len())
	case *arrow.ListType:
		return typeOf(of.ElemField()) + "[]"
	case *arrow.StructType:
		return "STRUCT(" + fieldTypes(of.Fields()) + ")"
	case arrow.UnionType:
		return "UNION(" + fieldTypes(of.Fields()) + ")"
	}
	return strings.ToUpper(field.Type.String())
}

func fieldTypes(fields []arrow.Field) string {
	types := make([]string, len(fields))
	for i, field := range fields {
		types[i] = field.Name + " " + typeOf(field)
	}
	return strings.Join(types, ", ")
}
