package routeros

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/go-routeros/routeros/v3/proto"
)

// chunked hands out a byte stream a few bytes per Read, cycling through sizes.
type chunked struct {
	data  []byte
	sizes []int
	i     int
	io.Writer
	io.Closer
}

func (c *chunked) Read(p []byte) (int, error) {
	if len(c.data) == 0 {
		return 0, io.EOF
	}
	n := min(c.sizes[c.i%len(c.sizes)], len(p), len(c.data))
	c.i++
	copy(p, c.data[:n])
	c.data = c.data[n:]
	return n, nil
}

func newChunked(data []byte, sizes ...int) *chunked {
	return &chunked{data: data, sizes: sizes, Writer: io.Discard, Closer: io.NopCloser(nil)}
}

// counting records how many bytes the guard passed on.
type counting struct {
	r io.Reader
	n int
}

func (c *counting) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

func sentences(t *testing.T, words ...[]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := proto.NewWriter(&b)
	for _, s := range words {
		w.BeginSentence()
		for _, word := range s {
			w.WriteWord(word)
		}
		if err := w.EndSentence(); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

// The guard follows word framing whatever way the stream is cut, so a
// valid reply reaches the library unchanged.
func TestLimitPassesValidRepliesSplitAnywhere(t *testing.T) {
	// Each length is the edge of a prefix form; a word of maxWord is
	// TestWordLimit's.
	var words [][]string
	for _, n := range []int{0x7F, 0x80, 0x3FFF, 0x4000} {
		words = append(words, []string{"!re", "=name=" + strings.Repeat("x", n-len("=name="))})
	}
	words = append(words, []string{"!re", "=pool=pool-tamu", "=address=10.20.0.10", "=x="}, []string{"!done"})
	stream := sentences(t, words...)
	// The four- and five-byte forms the library also accepts for short words.
	stream = append(stream, 0xE0, 0x00, 0x00, 0x03, '!', 'r', 'e', 0xF0, 0x00, 0x00, 0x00, 0x05, '=', 'a', '=', 'b', 'c', 0x00)
	words = append(words, []string{"!re", "=a=bc"})

	for _, sizes := range [][]int{{1}, {3, 1, 4}, {4096}, {1 << 20}} {
		r := proto.NewReader(limitReplies(newChunked(slices.Clone(stream), sizes...), maxWord, maxReply))
		for i, want := range words {
			sen, err := r.ReadSentence()
			if err != nil {
				t.Fatalf("sizes %v: sentence %d: %v", sizes, i, err)
			}
			got := []string{sen.Word}
			for _, p := range sen.List {
				got = append(got, "="+p.Key+"="+p.Value)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("sizes %v: sentence %d = %.40q, want %.40q", sizes, i, got, want)
			}
		}
	}
}

// A prefix over the limit, or with a first byte the protocol does not
// define, fails before its last byte is passed on, so the library never
// learns the length.
func TestLimitRefusesPrefixBeforeItIsParsed(t *testing.T) {
	ok := sentences(t, []string{"!re", "=name=kantor"})
	for _, prefix := range [][]byte{
		{0xC1, 0x00, 0x01},             // 65537 in three bytes
		{0xE0, 0x01, 0x00, 0x01},       // the same in four
		{0xF0, 0x00, 0x01, 0x00, 0x01}, // and in five
		{0xF0, 0xFF, 0xFF, 0xFF, 0xFF}, // 4 GiB
		{0xEF, 0xFF, 0xFF, 0xFF},
		{0xF8}, {0xFF},
	} {
		stream := append(slices.Clone(ok), prefix...)
		end := len(stream) // where the prefix ends
		stream = append(stream, make([]byte, 100)...)
		for _, sizes := range [][]int{{1}, {2}, {3}, {4096}} {
			var err error
			c := &counting{r: limitReplies(newChunked(slices.Clone(stream), sizes...), maxWord, maxReply)}
			r := proto.NewReader(c)
			for err == nil {
				_, err = r.ReadSentence()
			}
			if !errors.Is(err, ErrReplyTooLarge) || !strings.Contains(err.Error(), "Balasan router terlalu besar") {
				t.Fatalf("prefix % X sizes %v: err = %v", prefix, sizes, err)
			}
			if c.n >= end {
				t.Fatalf("prefix % X sizes %v: %d bytes passed on, the prefix ends at %d", prefix, sizes, c.n, end)
			}
		}
	}
}

// The budget counts every byte passed on since the last reset: a reply of
// exactly the budget passes, one byte more does not, a reset starts the next
// command afresh, and a refusal stays.
func TestLimitBudget(t *testing.T) {
	stream := sentences(t, []string{"!re", "=name=" + strings.Repeat("a", 200)}, []string{"!done"})
	// One byte per Read, so the library's buffer never reads ahead.
	l := limitReplies(newChunked(bytes.Repeat(stream, 3), 1), maxWord, int64(len(stream)))
	r := proto.NewReader(l)
	for range 2 {
		l.Reset()
		for _, want := range []string{"!re", "!done"} {
			if sen, err := r.ReadSentence(); err != nil || sen.Word != want {
				t.Fatalf("within budget: %v, %v", sen, err)
			}
		}
	}
	if _, err := r.ReadSentence(); !errors.Is(err, ErrReplyTooLarge) || !strings.Contains(err.Error(), "Balasan router terlalu besar") {
		t.Fatalf("over budget: err = %v", err)
	}
	l.Reset()
	if _, err := l.Read(make([]byte, 10)); !errors.Is(err, ErrReplyTooLarge) {
		t.Fatalf("after reset: err = %v, want the refusal to stay", err)
	}
}
