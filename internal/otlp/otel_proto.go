package otlp

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
)

const (
	otelJSON     = "application/json"
	otelProtobuf = "application/x-protobuf"
)

// otelProto is a payload in OTLP's Protobuf, for a collector that takes no
// JSON (#8607): the JSON export put into the messages of
// opentelemetry-proto, field by field, so both say the same. A field the
// messages below don't name is an error, never left out.
func otelProto(signal string, body []byte) ([]byte, error) {
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	if signal == "metrics" {
		return pbMetrics.encode(v)
	}
	return pbTraces.encode(v)
}

// pbMessage is one Protobuf message: the fields magpie sends, by their
// JSON names, in the order of their numbers.
type pbMessage []pbField

type pbField struct {
	name string
	num  uint64
	put  func(b []byte, num uint64, v any) ([]byte, error)
}

var (
	pbValue     = pbMessage{{"stringValue", 1, pbString}, {"intValue", 3, pbInt}}
	pbAttribute = pbMessage{{"key", 1, pbString}, {"value", 2, pbOne(pbValue)}}
	pbResource  = pbMessage{{"attributes", 1, pbMany(pbAttribute)}}
	pbScope     = pbMessage{{"name", 1, pbString}}
	pbStatus    = pbMessage{{"code", 3, pbInt}}
	pbSpan      = pbMessage{
		{"traceId", 1, pbHex}, {"spanId", 2, pbHex}, {"parentSpanId", 4, pbHex}, {"name", 5, pbString}, {"kind", 6, pbInt},
		{"startTimeUnixNano", 7, pbFixed64}, {"endTimeUnixNano", 8, pbFixed64}, {"attributes", 9, pbMany(pbAttribute)},
		{"status", 15, pbOne(pbStatus)}, {"flags", 16, pbFixed32}}
	pbScopeSpans    = pbMessage{{"scope", 1, pbOne(pbScope)}, {"spans", 2, pbMany(pbSpan)}}
	pbResourceSpans = pbMessage{{"resource", 1, pbOne(pbResource)}, {"scopeSpans", 2, pbMany(pbScopeSpans)}}
	pbTraces        = pbMessage{{"resourceSpans", 1, pbMany(pbResourceSpans)}}

	pbDataPoint = pbMessage{
		{"startTimeUnixNano", 2, pbFixed64}, {"timeUnixNano", 3, pbFixed64}, {"count", 4, pbFixed64}, {"sum", 5, pbDouble},
		{"bucketCounts", 6, pbPacked(uint64Bits)}, {"explicitBounds", 7, pbPacked(doubleBits)}, {"attributes", 9, pbMany(pbAttribute)}}
	pbHistogram       = pbMessage{{"dataPoints", 1, pbMany(pbDataPoint)}, {"aggregationTemporality", 2, pbInt}}
	pbMetric          = pbMessage{{"name", 1, pbString}, {"unit", 3, pbString}, {"histogram", 9, pbOne(pbHistogram)}}
	pbScopeMetrics    = pbMessage{{"scope", 1, pbOne(pbScope)}, {"metrics", 2, pbMany(pbMetric)}}
	pbResourceMetrics = pbMessage{{"resource", 1, pbOne(pbResource)}, {"scopeMetrics", 2, pbMany(pbScopeMetrics)}}
	pbMetrics         = pbMessage{{"resourceMetrics", 1, pbMany(pbResourceMetrics)}}
)

func (m pbMessage) encode(v any) ([]byte, error) {
	o, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%T is no message", v)
	}
	var b []byte
	known := 0
	for _, f := range m {
		x, ok := o[f.name]
		if !ok {
			continue
		}
		known++
		var err error
		if b, err = f.put(b, f.num, x); err != nil {
			return nil, fmt.Errorf("%s: %w", f.name, err)
		}
	}
	if known != len(o) {
		return nil, fmt.Errorf("a field with no number among %d", len(o))
	}
	return b, nil
}

// Protobuf's wire types.
const (
	pbVarint = 0
	pbI64    = 1
	pbLen    = 2
	pbI32    = 5
)

func pbTag(b []byte, num, wire uint64) []byte { return binary.AppendUvarint(b, num<<3|wire) }

func pbBytes(b []byte, num uint64, v []byte) []byte {
	return append(binary.AppendUvarint(pbTag(b, num, pbLen), uint64(len(v))), v...)
}

func pbString(b []byte, num uint64, v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, fmt.Errorf("%T is no string", v)
	}
	return pbBytes(b, num, []byte(s)), nil
}

func pbHex(b []byte, num uint64, v any) ([]byte, error) {
	s, ok := v.(string)
	if !ok {
		return nil, fmt.Errorf("%T is no id", v)
	}
	id, err := hex.DecodeString(s)
	if err != nil {
		return nil, err
	}
	return pbBytes(b, num, id), nil
}

// pbDigits is a number's digits: OTLP's JSON has 64-bit ones as strings.
func pbDigits(v any) string {
	switch n := v.(type) {
	case json.Number:
		return n.String()
	case string:
		return n
	}
	return ""
}

func pbInt(b []byte, num uint64, v any) ([]byte, error) {
	n, err := strconv.ParseInt(pbDigits(v), 10, 64)
	if err != nil {
		return nil, err
	}
	return binary.AppendUvarint(pbTag(b, num, pbVarint), uint64(n)), nil
}

func pbFixed32(b []byte, num uint64, v any) ([]byte, error) {
	n, err := strconv.ParseUint(pbDigits(v), 10, 32)
	if err != nil {
		return nil, err
	}
	return binary.LittleEndian.AppendUint32(pbTag(b, num, pbI32), uint32(n)), nil
}

func uint64Bits(v any) (uint64, error) { return strconv.ParseUint(pbDigits(v), 10, 64) }

func doubleBits(v any) (uint64, error) {
	f, err := strconv.ParseFloat(pbDigits(v), 64)
	return math.Float64bits(f), err
}

func pbFixed64(b []byte, num uint64, v any) ([]byte, error) {
	n, err := uint64Bits(v)
	return binary.LittleEndian.AppendUint64(pbTag(b, num, pbI64), n), err
}

func pbDouble(b []byte, num uint64, v any) ([]byte, error) {
	n, err := doubleBits(v)
	return binary.LittleEndian.AppendUint64(pbTag(b, num, pbI64), n), err
}

// pbPacked is a list of 8-byte numbers, one after another in one field.
func pbPacked(bits func(any) (uint64, error)) func([]byte, uint64, any) ([]byte, error) {
	return func(b []byte, num uint64, v any) ([]byte, error) {
		list, ok := v.([]any)
		if !ok {
			return nil, fmt.Errorf("%T is no list", v)
		}
		var in []byte
		for _, x := range list {
			n, err := bits(x)
			if err != nil {
				return nil, err
			}
			in = binary.LittleEndian.AppendUint64(in, n)
		}
		return pbBytes(b, num, in), nil
	}
}

func pbOne(m pbMessage) func([]byte, uint64, any) ([]byte, error) {
	return func(b []byte, num uint64, v any) ([]byte, error) {
		in, err := m.encode(v)
		if err != nil {
			return nil, err
		}
		return pbBytes(b, num, in), nil
	}
}

func pbMany(m pbMessage) func([]byte, uint64, any) ([]byte, error) {
	one := pbOne(m)
	return func(b []byte, num uint64, v any) ([]byte, error) {
		list, ok := v.([]any)
		if !ok && v != nil {
			return nil, fmt.Errorf("%T is no list", v)
		}
		for _, x := range list {
			var err error
			if b, err = one(b, num, x); err != nil {
				return nil, err
			}
		}
		return b, nil
	}
}

// pbRejected is how many spans or data points a collector's Protobuf reply
// says it turned away: its field 1 is partial_success, whose field 1 is the
// count. 0 for a reply that can't be read.
func pbRejected(b []byte) uint64 {
	_, partial := pbFirst(b)
	n, _ := pbFirst(partial)
	return n
}

// pbFirst is field 1 of the message b, as a number or as bytes.
func pbFirst(b []byte) (n uint64, in []byte) {
	for len(b) > 0 {
		tag, w := binary.Uvarint(b)
		if w <= 0 {
			return 0, nil
		}
		b = b[w:]
		var v uint64
		var data []byte
		switch tag & 7 {
		case pbVarint:
			if v, w = binary.Uvarint(b); w <= 0 {
				return 0, nil
			}
		case pbLen:
			l, n := binary.Uvarint(b)
			if n <= 0 || l > uint64(len(b)-n) {
				return 0, nil
			}
			w = n + int(l)
			data = b[n:w]
		case pbI64:
			w = 8
		case pbI32:
			w = 4
		default:
			return 0, nil
		}
		if w > len(b) {
			return 0, nil
		}
		if tag>>3 == 1 {
			return v, data
		}
		b = b[w:]
	}
	return 0, nil
}
