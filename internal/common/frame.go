package common

import (
	"io"
	"log/slog"
	"sync"

	"github.com/Rikonardo/meshmud/internal/common/protobuf"
)

const (
	MagicStart1      = byte(0x94)
	MagicStart2      = byte(0xc3)
	MaxPayloadLength = 512
)

type Frame struct {
	header [4]byte
	data   []byte

	parseFromRadio func() (*protobuf.FromRadio, error)
}

func NewFrame(header [4]byte, data []byte) *Frame {
	var headerCopy [4]byte
	var dataCopy []byte

	dataCopy = make([]byte, len(data))

	copy(headerCopy[:], header[:])
	copy(dataCopy, data)

	return &Frame{
		header: headerCopy,
		data:   dataCopy,
		parseFromRadio: sync.OnceValues(func() (*protobuf.FromRadio, error) {
			return protobuf.ParseFromRadio(dataCopy)
		}),
	}
}

func NewPBOnlyFrame(data []byte) *Frame {
	header := [4]byte{MagicStart1, MagicStart2, byte(len(data) >> 8), byte(len(data) & 0xff)}

	return NewFrame(header, data)
}

func (f *Frame) WriteTo(w io.Writer) (n int64, err error) {
	headerWritten, err := w.Write(f.header[:])
	if err != nil {
		return int64(headerWritten), err
	}

	dataWritten, err := w.Write(f.data)
	if err != nil {
		return int64(headerWritten + dataWritten), err
	}

	return int64(headerWritten + dataWritten), nil
}

func (f *Frame) WriteToNoHeader(w io.Writer) (n int64, err error) {
	dataWritten, err := w.Write(f.data)
	if err != nil {
		return int64(dataWritten), err
	}

	return int64(dataWritten), nil
}

func (f *Frame) ParseFromRadio() (*protobuf.FromRadio, error) {
	return f.parseFromRadio()
}

func NewFrameCollector(logger *slog.Logger) *FrameCollector {
	return &FrameCollector{
		logger: logger,
	}
}

// FrameCollector searches for frames in a byte stream and collects them. It accepts data chunks that may contain zero,
// one, or multiple frames, and handles cases where frames are split across multiple chunks.
type FrameCollector struct {
	logger           *slog.Logger
	headerBuffer     [4]byte
	headerBufferFill int
	pbBuffer         [512]byte
	pbBufferFill     int
	pbLength         int

	parsedBuffer []byte
	parsingIndex int
}

func (c *FrameCollector) Collect(data []byte) []*Frame {
	c.parsedBuffer = data

	var frames []*Frame

	for {
		if c.parsingIndex >= len(c.parsedBuffer) && (c.headerBufferFill < 4 || c.pbBufferFill != c.pbLength) {
			break
		} else if c.headerBufferFill == 0 {
			c.findStart1()
		} else if c.headerBufferFill < 4 {
			c.loadHeader()
		} else if c.pbBufferFill < c.pbLength {
			c.loadBody()
		} else {
			frame := NewFrame(c.headerBuffer, c.pbBuffer[:c.pbBufferFill])
			frames = append(frames, frame)

			c.Reset()
		}
	}

	c.parsedBuffer = nil
	c.parsingIndex = 0

	return frames
}

func (c *FrameCollector) findStart1() {
	for ; c.parsingIndex < len(c.parsedBuffer); c.parsingIndex++ {
		if c.parsedBuffer[c.parsingIndex] == MagicStart1 {
			c.headerBuffer[0] = MagicStart1
			c.headerBufferFill = 1
			c.parsingIndex++
			return
		}
	}
}

func (c *FrameCollector) loadHeader() {
	if c.headerBufferFill == 1 && c.parsingIndex < len(c.parsedBuffer) {
		if c.parsedBuffer[c.parsingIndex] == MagicStart2 {
			c.headerBuffer[1] = MagicStart2
			c.headerBufferFill = 2
			c.parsingIndex++
		} else {
			c.headerBufferFill = 0
			return // invalid header, start searching for frame start again
		}
	}

	for ; c.headerBufferFill < 4 && c.parsingIndex < len(c.parsedBuffer); c.parsingIndex++ {
		c.headerBuffer[c.headerBufferFill] = c.parsedBuffer[c.parsingIndex]
		c.headerBufferFill++
	}

	if c.headerBufferFill == 4 {
		c.pbLength = int(c.headerBuffer[2])<<8 | int(c.headerBuffer[3])

		if c.pbLength > MaxPayloadLength {
			c.headerBufferFill = 0
			return // invalid payload length, start searching for frame start again
		}
	}
}

func (c *FrameCollector) loadBody() {
	for ; c.pbBufferFill < c.pbLength && c.parsingIndex < len(c.parsedBuffer); c.parsingIndex++ {
		c.pbBuffer[c.pbBufferFill] = c.parsedBuffer[c.parsingIndex]
		c.pbBufferFill++
	}
}

func (c *FrameCollector) Reset() {
	c.headerBufferFill = 0
	c.pbBufferFill = 0
	c.pbLength = 0
}
