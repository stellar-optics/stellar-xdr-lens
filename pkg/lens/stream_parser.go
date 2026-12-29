package lens

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// Sentinel errors for stream parsing.
var (
	ErrRecordTooLarge = errors.New("XDR stream record exceeds maximum allowed size")
	ErrPrematureEOF   = errors.New("premature end of XDR stream while reading record")
	ErrInvalidFraming = errors.New("invalid or corrupted XDR stream framing")
	errStreamClosed   = errors.New("stream parser is closed")
)

// Default limits for streaming parser.
const (
	defaultMaxRecordSize  = 64 * 1024 * 1024 // 64 MB maximum record size
	defaultBufferSize     = 64 * 1024        // 64 KB read buffer
	rFC5531LastFragMask   = 0x80000000       // Highest bit indicates final fragment
	rFC5531LengthMask     = 0x7FFFFFFF       // Lower 31 bits encode fragment length
	maxFragmentsPerRecord = 65536            // Maximum RFC 5531 fragments per single record
)

// StreamFraming defines the framing protocol used by the stream.
type streamFraming int

const (
	// FramingAuto automatically detects RFC 5531, length-prefixed, or base64 lines.
	framingAuto streamFraming = iota
	// FramingRecordMarking uses RFC 5531 / RFC 4506 4-byte fragment headers.
	framingRecordMarking
	// FramingLengthPrefixed uses simple 4-byte big-endian uint32 length prefixes.
	framingLengthPrefixed
	// FramingBase64Lines parses newline-delimited base64 XDR strings.
	framingBase64Lines
)

// String returns the name of the framing mode.
func (f streamFraming) String() string {
	switch f {
	case framingAuto:
		return "auto"
	case framingRecordMarking:
		return "record-marking (RFC 5531)"
	case framingLengthPrefixed:
		return "length-prefixed"
	case framingBase64Lines:
		return "base64-lines"
	default:
		return "unknown"
	}
}

// StreamOption configures a StreamParser.
type streamOption func(*streamParser)

// WithFraming configures the framing protocol.
func withFraming(f streamFraming) streamOption {
	return func(p *streamParser) {
		p.framing = f
	}
}

// WithMaxRecordSize sets the maximum allowed size in bytes for a single XDR record.
func withMaxRecordSize(maxSize uint32) streamOption {
	return func(p *streamParser) {
		if maxSize > 0 {
			p.maxRecordSize = maxSize
		}
	}
}

// WithBufferSize sets the size of the internal buffered reader.
func withBufferSize(size int) streamOption {
	return func(p *streamParser) {
		if size > 0 {
			p.bufSize = size
		}
	}
}

// StreamParser parses framed XDR streams item by item without buffering entire files in memory.
type streamParser struct {
	r             io.Reader
	reader        *bufio.Reader
	framing       streamFraming
	detected      streamFraming
	maxRecordSize uint32
	bufSize       int
	chunkIndex    int64
	totalBytes    int64
	closed        bool
}

// NewStreamParser constructs a new streaming XDR parser.
func NewStreamParser(r io.Reader, opts ...streamOption) *streamParser {
	p := &streamParser{
		r:             r,
		framing:       framingAuto,
		maxRecordSize: defaultMaxRecordSize,
		bufSize:       defaultBufferSize,
	}

	for _, opt := range opts {
		opt(p)
	}

	p.reader = bufio.NewReaderSize(r, p.bufSize)
	return p
}

// Framing returns the detected or configured framing mechanism.
func (p *streamParser) Framing() streamFraming {
	if p.framing != framingAuto {
		return p.framing
	}
	return p.detected
}

// ChunkIndex returns the index of the most recently read record (0-based).
func (p *streamParser) ChunkIndex() int64 {
	return p.chunkIndex
}

// BytesRead returns the total number of bytes read from the underlying stream.
func (p *streamParser) BytesRead() int64 {
	return p.totalBytes
}

// Next reads and returns the next complete XDR record bytes from the stream.
// Returns io.EOF when the end of the stream is reached cleanly.
// A record-marked entry with no payload returns ErrEmptyInput. The next
// call can still read a subsequent record.
func (p *streamParser) Next() ([]byte, error) {
	if p.closed {
		return nil, errStreamClosed
	}

	if p.framing == framingAuto && p.detected == framingAuto {
		detected, err := p.detectFraming()
		if err != nil {
			return nil, err
		}
		p.detected = detected
	}

	effectiveFraming := p.framing
	if effectiveFraming == framingAuto {
		effectiveFraming = p.detected
	}

	var record []byte
	var err error

	switch effectiveFraming {
	case framingRecordMarking:
		record, err = p.readRecordMarking()
	case framingLengthPrefixed:
		record, err = p.readLengthPrefixed()
	case framingBase64Lines:
		record, err = p.readBase64Line()
	default:
		return nil, fmt.Errorf("%w: unrecognized framing type", ErrInvalidFraming)
	}

	if err != nil {
		if errors.Is(err, io.EOF) {
			p.closed = true
		}
		return nil, err
	}

	p.chunkIndex++
	return record, nil
}

// NextNode reads the next record and converts it to a neutral Node tree using type auto-detection.
func (p *streamParser) NextNode() (*Node, error) {
	record, err := p.Next()
	if err != nil {
		return nil, err
	}

	b64 := base64.StdEncoding.EncodeToString(record)
	val, err := Decode(b64)
	if err != nil {
		return nil, fmt.Errorf("chunk [%d]: %w", p.chunkIndex-1, err)
	}

	return val.Node, nil
}

// NextInto reads the next record and unmarshals it into the destination struct.
func (p *streamParser) NextInto(dest any) error {
	record, err := p.Next()
	if err != nil {
		return err
	}

	readBytes, err := xdr.Unmarshal(bytes.NewReader(record), dest)
	if err != nil {
		return fmt.Errorf("chunk [%d] unmarshal error: %w", p.chunkIndex-1, err)
	}
	if readBytes != len(record) {
		return fmt.Errorf("chunk [%d]: %w (consumed %d, expected %d)", p.chunkIndex-1, ErrTrailingGarbage, readBytes, len(record))
	}

	return nil
}

// Drain reads all remaining records in the stream, returning the total count of records.
func (p *streamParser) Drain() (int64, error) {
	count := int64(0)
	for {
		_, err := p.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return count, nil
			}
			return count, err
		}
		count++
	}
}

func (p *streamParser) detectFraming() (streamFraming, error) {
	peekBytes, err := p.reader.Peek(4)
	if err != nil {
		if errors.Is(err, io.EOF) && len(peekBytes) == 0 {
			return framingAuto, io.EOF
		}
		return framingAuto, fmt.Errorf("%w: failed reading initial bytes: %w", ErrPrematureEOF, err)
	}

	// Check if printable ASCII characters indicating base64 text
	isASCII := true
	for _, b := range peekBytes {
		if (b < '0' || b > '9') && (b < 'a' || b > 'z') && (b < 'A' || b > 'Z') && b != '+' && b != '/' && b != '=' && b != '\n' && b != '\r' {
			isASCII = false
			break
		}
	}
	if isASCII {
		return framingBase64Lines, nil
	}

	header := binary.BigEndian.Uint32(peekBytes)
	// In RFC 5531, bit 31 is the last-fragment bit. If set, header & RFC5531LastFragMask != 0.
	if (header & rFC5531LastFragMask) != 0 {
		return framingRecordMarking, nil
	}

	return framingLengthPrefixed, nil
}

func (p *streamParser) readRecordMarking() ([]byte, error) {
	var record bytes.Buffer
	var totalSize uint64
	fragments := 0

	for {
		var headerBuf [4]byte
		n, err := io.ReadFull(p.reader, headerBuf[:])
		p.totalBytes += int64(n)
		if err != nil {
			if errors.Is(err, io.EOF) && record.Len() == 0 && fragments == 0 {
				return nil, io.EOF
			}
			return nil, fmt.Errorf("%w: record marking fragment header: %w", ErrPrematureEOF, err)
		}

		fragments++
		if fragments > maxFragmentsPerRecord {
			return nil, fmt.Errorf("%w: record exceeds maximum fragment count %d", ErrInvalidFraming, maxFragmentsPerRecord)
		}

		header := binary.BigEndian.Uint32(headerBuf[:])
		isLast := (header & rFC5531LastFragMask) != 0
		fragLen := header & rFC5531LengthMask

		if fragLen == 0 && isLast {
			if record.Len() == 0 {
				return nil, fmt.Errorf("%w: record marking frame has no payload", ErrEmptyInput)
			}
			break
		}

		totalSize += uint64(fragLen)
		if totalSize > uint64(p.maxRecordSize) {
			return nil, fmt.Errorf("%w: size %d exceeds limit %d", ErrRecordTooLarge, totalSize, p.maxRecordSize)
		}

		copied, err := io.CopyN(&record, p.reader, int64(fragLen))
		p.totalBytes += copied
		if err != nil {
			return nil, fmt.Errorf("%w: record marking fragment data: %w", ErrPrematureEOF, err)
		}

		if isLast {
			break
		}
	}

	return record.Bytes(), nil
}

func (p *streamParser) readLengthPrefixed() ([]byte, error) {
	var headerBuf [4]byte
	n, err := io.ReadFull(p.reader, headerBuf[:])
	p.totalBytes += int64(n)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, io.EOF
		}
		return nil, fmt.Errorf("%w: length prefix: %w", ErrPrematureEOF, err)
	}

	length := binary.BigEndian.Uint32(headerBuf[:])
	if length > p.maxRecordSize {
		return nil, fmt.Errorf("%w: length %d exceeds limit %d", ErrRecordTooLarge, length, p.maxRecordSize)
	}

	if length == 0 {
		return []byte{}, nil
	}
	var data bytes.Buffer
	copied, err := io.CopyN(&data, p.reader, int64(length))
	p.totalBytes += copied
	if err != nil {
		return nil, fmt.Errorf("%w: record data: %w", ErrPrematureEOF, err)
	}

	return data.Bytes(), nil
}

// readBoundedLine reads up to and including the next newline, failing with
// ErrRecordTooLarge once the line is longer than any record of the configured
// maximum size could be when base64-encoded. Without the bound a stream with no
// newline would be buffered whole.
func (p *streamParser) readBoundedLine() (string, error) {
	limit := (int64(p.maxRecordSize)+2)/3*4 + 2 // encoded record plus "\r\n"
	var line []byte
	for {
		chunk, err := p.reader.ReadSlice('\n')
		line = append(line, chunk...)
		if int64(len(line)) > limit {
			return string(line), fmt.Errorf("%w: line longer than %d bytes", ErrRecordTooLarge, limit)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return string(line), err
	}
}

func (p *streamParser) readBase64Line() ([]byte, error) {
	for {
		rawLine, err := p.readBoundedLine()
		p.totalBytes += int64(len(rawLine))
		line := strings.TrimSpace(rawLine)
		if errors.Is(err, ErrRecordTooLarge) {
			return nil, err
		}

		if line != "" {
			data, decErr := base64.StdEncoding.DecodeString(line)
			if decErr != nil {
				return nil, fmt.Errorf("%w: malformed base64 line: %w", ErrInvalidFraming, decErr)
			}
			if uint32(len(data)) > p.maxRecordSize {
				return nil, fmt.Errorf("%w: size %d exceeds limit %d", ErrRecordTooLarge, len(data), p.maxRecordSize)
			}
			return data, nil
		}

		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, io.EOF
			}
			return nil, fmt.Errorf("reading base64 stream: %w", err)
		}
	}
}

// WriteRecordMarking writes a record into w using RFC 5531 / RFC 4506 Record Marking framing.
// If maxFragmentSize is greater than 0 and smaller than len(record), the record is split across multiple fragments.
// An empty record writes a single header, which Next reports as ErrEmptyInput.
func WriteRecordMarking(w io.Writer, record []byte, maxFragmentSize uint32) error {
	if len(record) == 0 {
		var header [4]byte
		binary.BigEndian.PutUint32(header[:], rFC5531LastFragMask)
		_, err := w.Write(header[:])
		return err
	}

	if maxFragmentSize == 0 || maxFragmentSize >= uint32(len(record)) {
		var header [4]byte
		headerVal := rFC5531LastFragMask | uint32(len(record))
		binary.BigEndian.PutUint32(header[:], headerVal)
		if _, err := w.Write(header[:]); err != nil {
			return err
		}
		_, err := w.Write(record)
		return err
	}

	// Split into fragments
	offset := uint32(0)
	total := uint32(len(record))

	for offset < total {
		remaining := total - offset
		chunkSize := maxFragmentSize
		isLast := false
		if remaining <= maxFragmentSize {
			chunkSize = remaining
			isLast = true
		}

		headerVal := chunkSize
		if isLast {
			headerVal |= rFC5531LastFragMask
		}

		var header [4]byte
		binary.BigEndian.PutUint32(header[:], headerVal)
		if _, err := w.Write(header[:]); err != nil {
			return err
		}
		if _, err := w.Write(record[offset : offset+chunkSize]); err != nil {
			return err
		}

		offset += chunkSize
	}

	return nil
}

// WriteLengthPrefixed writes a record into w using 4-byte big-endian uint32 length prefix.
func writeLengthPrefixed(w io.Writer, record []byte) error {
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(record)))
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err := w.Write(record)
	return err
}

// WriteBase64Line writes a record into w as a base64 encoded line.
func writeBase64Line(w io.Writer, record []byte) error {
	b64 := base64.StdEncoding.EncodeToString(record)
	_, err := fmt.Fprintln(w, b64)
	return err
}
