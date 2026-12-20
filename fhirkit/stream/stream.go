package stream

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	bcrpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/bundle_and_contained_resource_go_proto"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/fhirkit/codec"
)

const (
	// DefaultMaxRecordBytes is the default per-record framing limit (10 MiB).
	DefaultMaxRecordBytes = 10 * 1024 * 1024

	// ContentTypeProtoDelimited is the media type for varint-delimited ContainedResource streams.
	ContentTypeProtoDelimited = "application/fhir+protobuf; framing=delimited"

	// maxEagerFrameAlloc caps eager single-slice allocation for length-prefixed frames
	// so truncated inputs declaring multi-megabyte sizes cannot trigger OOM amplification.
	maxEagerFrameAlloc = 64 * 1024
)

// ErrRecordTooLarge indicates an NDJSON line, delimited protobuf frame, or Bundle entry
// exceeds the configured maximum byte size.
var ErrRecordTooLarge = errors.New("stream: FHIR record exceeds maximum byte size")

// NDJSONReader streams FHIR R4 resources from an application/fhir+ndjson reader
// without inheriting bufio.Scanner's 64 KiB token limit.
type NDJSONReader struct {
	br              *bufio.Reader
	expectedResType string
	maxRecordBytes  int
}

// NewNDJSONReader returns an NDJSONReader bounded by maxRecordBytes per line
// (<= 0 defaults to DefaultMaxRecordBytes).
func NewNDJSONReader(r io.Reader, maxRecordBytes int) *NDJSONReader {
	return NewNDJSONReaderWithType(r, "", maxRecordBytes)
}

// NewNDJSONReaderWithType returns an NDJSONReader that validates each resource against expectedResType when non-empty.
func NewNDJSONReaderWithType(r io.Reader, expectedResType string, maxRecordBytes int) *NDJSONReader {
	if maxRecordBytes <= 0 {
		maxRecordBytes = DefaultMaxRecordBytes
	}
	br, ok := r.(*bufio.Reader)
	if !ok {
		br = bufio.NewReader(r)
	}
	return &NDJSONReader{
		br:              br,
		expectedResType: expectedResType,
		maxRecordBytes:  maxRecordBytes,
	}
}

// Next reads and decodes the next non-blank NDJSON line as a FHIR R4 dynamicpb.Message.
// Returns io.EOF when the stream ends cleanly.
func (r *NDJSONReader) Next() (string, *dynamicpb.Message, error) {
	for {
		line, err := readBoundedLine(r.br, r.maxRecordBytes)
		if err != nil {
			return "", nil, err
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		return codec.UnmarshalJSON(r.expectedResType, trimmed)
	}
}

// NextContained reads the next NDJSON resource and wraps it in a ContainedResource.
func (r *NDJSONReader) NextContained() (*bcrpb.ContainedResource, error) {
	resType, msg, err := r.Next()
	if err != nil {
		return nil, err
	}
	return codec.WrapContained(resType, msg)
}

func readBoundedLine(br *bufio.Reader, maxBytes int) ([]byte, error) {
	var buf []byte
	for {
		b, err := br.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				if len(buf) == 0 {
					return nil, io.EOF
				}
				return buf, nil
			}
			return nil, err
		}
		if b == '\n' {
			if len(buf) > 0 && buf[len(buf)-1] == '\r' {
				buf = buf[:len(buf)-1]
			}
			return buf, nil
		}
		if len(buf) >= maxBytes {
			return nil, ErrRecordTooLarge
		}
		buf = append(buf, b)
	}
}

// NDJSONWriter encodes FHIR R4 proto messages as application/fhir+ndjson lines.
type NDJSONWriter struct {
	w io.Writer
}

// NewNDJSONWriter creates an NDJSONWriter writing to w.
func NewNDJSONWriter(w io.Writer) *NDJSONWriter {
	return &NDJSONWriter{w: w}
}

// Write encodes msg as flat FHIR R4 JSON followed by a newline.
func (w *NDJSONWriter) Write(resType string, msg proto.Message) error {
	rawJSON, err := codec.MarshalJSON(resType, msg)
	if err != nil {
		return err
	}
	if _, err := w.w.Write(rawJSON); err != nil {
		return err
	}
	_, err = w.w.Write([]byte{'\n'})
	return err
}

// ProtoDelimReader reads varint-length-delimited google.fhir.r4.core.ContainedResource frames
// (wire-compatible with google.golang.org/protobuf/encoding/protodelim).
type ProtoDelimReader struct {
	br             *bufio.Reader
	maxRecordBytes int
}

// NewProtoDelimReader returns a ProtoDelimReader bounded by maxRecordBytes per frame
// (<= 0 defaults to DefaultMaxRecordBytes).
func NewProtoDelimReader(r io.Reader, maxRecordBytes int) *ProtoDelimReader {
	if maxRecordBytes <= 0 {
		maxRecordBytes = DefaultMaxRecordBytes
	}
	br, ok := r.(*bufio.Reader)
	if !ok {
		br = bufio.NewReader(r)
	}
	return &ProtoDelimReader{
		br:             br,
		maxRecordBytes: maxRecordBytes,
	}
}

// NextContained reads and unmarshals the next length-delimited ContainedResource frame.
// Returns io.EOF cleanly at frame boundaries and io.ErrUnexpectedEOF on truncated frames.
func (r *ProtoDelimReader) NextContained() (*bcrpb.ContainedResource, error) {
	size, err := binary.ReadUvarint(r.br)
	if err != nil {
		return nil, err
	}
	if size > uint64(r.maxRecordBytes) {
		return nil, ErrRecordTooLarge
	}

	var buf []byte
	if size <= maxEagerFrameAlloc {
		buf = make([]byte, int(size))
		if _, err := io.ReadFull(r.br, buf); err != nil {
			if errors.Is(err, io.EOF) {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
	} else {
		buf, err = io.ReadAll(io.LimitReader(r.br, int64(size)))
		if err != nil {
			return nil, err
		}
		if uint64(len(buf)) != size {
			return nil, io.ErrUnexpectedEOF
		}
	}

	cr := &bcrpb.ContainedResource{}
	if err := proto.Unmarshal(buf, cr); err != nil {
		return nil, fmt.Errorf("stream: unmarshal ContainedResource frame: %w", err)
	}
	return cr, nil
}

// Next reads the next ContainedResource frame and returns its FHIR resourceType
// and canonical serialized resource proto wire bytes.
func (r *ProtoDelimReader) Next() (string, []byte, error) {
	cr, err := r.NextContained()
	if err != nil {
		return "", nil, err
	}
	resType, pm, err := codec.UnwrapContained(cr)
	if err != nil {
		return "", nil, err
	}
	wire, err := proto.Marshal(pm.Interface())
	if err != nil {
		return "", nil, fmt.Errorf("stream: marshal unwrapped %s: %w", resType, err)
	}
	return resType, wire, nil
}

// ProtoDelimWriter writes varint-length-delimited ContainedResource frames.
type ProtoDelimWriter struct {
	w io.Writer
}

// NewProtoDelimWriter creates a ProtoDelimWriter writing to w.
func NewProtoDelimWriter(w io.Writer) *ProtoDelimWriter {
	return &ProtoDelimWriter{w: w}
}

// WriteContained marshals cr and writes it prefixed by its uvarint byte length.
func (w *ProtoDelimWriter) WriteContained(cr *bcrpb.ContainedResource) error {
	if cr == nil {
		return errors.New("stream: nil ContainedResource")
	}
	wire, err := proto.Marshal(cr)
	if err != nil {
		return err
	}
	var lenBuf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(lenBuf[:], uint64(len(wire)))
	if _, err := w.w.Write(lenBuf[:n]); err != nil {
		return err
	}
	_, err = w.w.Write(wire)
	return err
}

// WriteResource wraps msg in a ContainedResource and writes it as a delimited frame.
func (w *ProtoDelimWriter) WriteResource(resType string, msg proto.Message) error {
	cr, err := codec.WrapContained(resType, msg)
	if err != nil {
		return err
	}
	return w.WriteContained(cr)
}

// SplitBundle splits bundle into sub-bundles preserving bundle.Type while keeping
// each chunk within maxEntries and serialized proto.Size <= maxBytes.
// Non-positive limits disable that specific bound.
func SplitBundle(bundle *bcrpb.Bundle, maxEntries, maxBytes int) ([]*bcrpb.Bundle, error) {
	if bundle == nil {
		return nil, errors.New("stream: nil Bundle")
	}
	if len(bundle.Entry) == 0 {
		return []*bcrpb.Bundle{{Type: bundle.Type}}, nil
	}

	var out []*bcrpb.Bundle
	cur := &bcrpb.Bundle{Type: bundle.Type}

	for _, entry := range bundle.Entry {
		if maxBytes > 0 {
			single := &bcrpb.Bundle{
				Type:  bundle.Type,
				Entry: []*bcrpb.Bundle_Entry{entry},
			}
			if proto.Size(single) > maxBytes {
				return nil, ErrRecordTooLarge
			}
		}

		cur.Entry = append(cur.Entry, entry)
		overEntries := maxEntries > 0 && len(cur.Entry) > maxEntries
		overBytes := maxBytes > 0 && proto.Size(cur) > maxBytes
		if (overEntries || overBytes) && len(cur.Entry) > 1 {
			cur.Entry = cur.Entry[:len(cur.Entry)-1]
			out = append(out, cur)
			cur = &bcrpb.Bundle{
				Type:  bundle.Type,
				Entry: []*bcrpb.Bundle_Entry{entry},
			}
		}
	}

	if len(cur.Entry) > 0 {
		out = append(out, cur)
	}
	return out, nil
}
