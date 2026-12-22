package routeros

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/go-routeros/routeros/v3"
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

// The budget counts what was passed on since the last reset: a reply that
// costs exactly the budget passes, one byte more does not, a reset starts the
// next command afresh, and a refusal stays.
func TestLimitBudget(t *testing.T) {
	stream := sentences(t, []string{"!re", "=name=" + strings.Repeat("a", 200)}, []string{"!done"})
	cost := int64(len(stream) + 5*wordCost + 2*sentenceCost) // five words with the two empty ones, two sentences
	// One byte per Read, so the library's buffer never reads ahead.
	l := limitReplies(newChunked(bytes.Repeat(stream, 3), 1), maxWord, cost)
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

// Each word costs its bytes and wordCost, and each sentence end sentenceCost
// more: the library's heap grows per word and per sentence, not per byte.
func TestLimitChargesWordsAndSentences(t *testing.T) {
	minimal := []byte{3, '!', 'r', 'e', 2, '=', 'a', 0} // three words, one sentence
	cost := int64(len(minimal) + 3*wordCost + sentenceCost)
	if wordCost != 64 || sentenceCost != 512 {
		t.Fatalf("wordCost %d, sentenceCost %d", wordCost, sentenceCost)
	}
	for _, tc := range []struct {
		name   string
		stream []byte
		budget int64
		ok     bool
	}{
		{"exactly the budget", minimal, cost, true},
		{"one byte short", minimal, cost - 1, false},
		// An empty word in two bytes still ends a sentence.
		{"long empty word", []byte{3, '!', 'r', 'e', 0x80, 0x00}, 6 + 2*wordCost + sentenceCost, true},
		{"long empty word, short", []byte{3, '!', 'r', 'e', 0x80, 0x00}, 6 + 2*wordCost + sentenceCost - 1, false},
	} {
		l := limitReplies(newChunked(slices.Clone(tc.stream), 1), maxWord, tc.budget)
		var err error
		for err == nil {
			_, err = l.Read(make([]byte, 1))
		}
		if tc.ok != (err == io.EOF) || !tc.ok && !errors.Is(err, ErrReplyTooLarge) {
			t.Errorf("%s: err = %v", tc.name, err)
		}
	}
}

// repeated yields pattern n times, then tail.
type repeated struct {
	pattern, tail []byte
	n, off        int
}

func (r *repeated) Read(p []byte) (int, error) {
	k := 0
	for k < len(p) {
		switch {
		case r.n > 0:
			c := copy(p[k:], r.pattern[r.off:])
			k += c
			if r.off += c; r.off == len(r.pattern) {
				r.off, r.n = 0, r.n-1
			}
		case len(r.tail) > 0:
			c := copy(p[k:], r.tail)
			k += c
			r.tail = r.tail[c:]
		default:
			if k == 0 {
				return 0, io.EOF
			}
			return k, nil
		}
	}
	return k, nil
}

// skipVolumeUnderRace skips a test that drives go-routeros through some
// 10^5 reads. The library starts a goroutine for every read, which -race
// slows down a hundredfold; such tests are about volume and memory, not
// concurrency, and the guard's locking is run under -race by the others.
func skipVolumeUnderRace(t *testing.T) {
	t.Helper()
	if RaceEnabled {
		t.Skip("volume test: too slow under -race")
	}
}

var errHeapTooLarge = errors.New("live heap over the limit")

// heapProbe measures the live heap each time the library asks for more of
// the reply, while it holds every sentence read so far. It gives up past
// limit, so a failing run stays small.
type heapProbe struct {
	io.Reader
	base, peak, limit uint64
	reads             int
}

func (h *heapProbe) Read(p []byte) (int, error) {
	if h.reads++; h.reads <= 1024 || h.reads%256 == 0 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		if m.HeapAlloc > h.base {
			h.peak = max(h.peak, m.HeapAlloc-h.base)
		}
		if h.peak > h.limit {
			return 0, errHeapTooLarge
		}
	}
	return h.Reader.Read(p)
}

// The re-review's reproduction: 32 MiB of 8-byte "!re =a" sentences passed
// the byte budget and left 1.8 GiB live. Charged per word and per sentence,
// the reply is refused while the heap it built is small.
func TestLimitBoundsMemoryOfMinimalSentences(t *testing.T) {
	skipVolumeUnderRace(t)
	sentence := []byte{3, '!', 'r', 'e', 2, '=', 'a', 0}
	done := []byte{5, '!', 'd', 'o', 'n', 'e', 0}
	n := (maxReply - len(done)) / len(sentence)
	probe := &heapProbe{Reader: &repeated{pattern: sentence, tail: done, n: n}, limit: 64 << 20}
	rwc := struct {
		io.Reader
		io.Writer
		io.Closer
	}{probe, io.Discard, io.NopCloser(nil)}
	c, err := routeros.NewClient(limitReplies(rwc, maxWord, maxReply))
	if err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	probe.base = before.HeapAlloc
	reply, err := c.Run(cmdLeases)
	runtime.ReadMemStats(&after)
	if errors.Is(err, errHeapTooLarge) {
		t.Fatalf("live heap passed %d MiB after %d reads", probe.limit>>20, probe.reads)
	}
	if !errors.Is(err, ErrReplyTooLarge) {
		n := 0
		if reply != nil {
			n = len(reply.Re)
		}
		t.Fatalf("err = %v after %d sentences, want ErrReplyTooLarge", err, n)
	}
	allocated := after.TotalAlloc - before.TotalAlloc
	t.Logf("refused after %d reads: peak live heap %.1f MiB, allocated %.1f MiB", probe.reads, float64(probe.peak)/(1<<20), float64(allocated)/(1<<20))
	if probe.peak >= 32<<20 || allocated >= 128<<20 {
		t.Fatalf("peak live heap %d MiB, allocated %d MiB", probe.peak>>20, allocated>>20)
	}
}

// lease is one sentence as the fake router sends a lease: keys sorted, and
// here every key the lease command lists in its proplist.
func leaseSentence(i int) []string {
	ip := fmt.Sprintf("10.%d.%d.%d", i>>16&0xff, i>>8&0xff, i&0xff)
	mac := fmt.Sprintf("3C:22:FB:%02X:%02X:%02X", i>>16&0xff, i>>8&0xff, i&0xff)
	return []string{"!re",
		"=active-address=" + ip, "=active-mac-address=" + mac, "=address=" + ip,
		"=comment=kamar-" + strconv.Itoa(i), "=expires-after=23h59m59s", "=host-name=laptop-keuangan-" + strconv.Itoa(i),
		"=mac-address=" + mac, "=server=dhcp-kantor", "=status=bound"}
}

// 20 000 leases with every proplist key set, the longest honest shape, fit
// the budget.
func TestLimitCostOfTwentyThousandLeases(t *testing.T) {
	words := make([][]string, 0, 20001)
	for i := range 20000 {
		words = append(words, leaseSentence(i))
	}
	words = append(words, []string{"!done"})
	l := limitReplies(newChunked(sentences(t, words...), 4096), maxWord, maxReply)
	if _, err := io.Copy(io.Discard, l); err != nil {
		t.Fatalf("20 000 leases refused: %v", err)
	}
	t.Logf("20 000 leases use %.1f MiB of the %d MiB budget", float64(maxReply-l.left)/(1<<20), maxReply>>20)
}
