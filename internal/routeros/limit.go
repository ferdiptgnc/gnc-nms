package routeros

import (
	"errors"
	"fmt"
	"io"
	"sync"
)

// Limits on what a router may send. go-routeros allocates a word's length as
// soon as it reads the length prefix, so a hostile router could make it
// allocate gigabytes; these are checked on the raw stream instead.
//
// The budget bounds the heap a reply builds, not only its bytes: go-routeros
// keeps a *Sentence, a map and a pair list for every sentence and an entry
// per word, about 460 bytes for an 8-byte "!re =a". So each word is charged
// wordCost and each sentence end sentenceCost on top of its bytes.
const (
	maxWord  = 64 << 10 // bytes in one word
	maxReply = 32 << 20 // cost of one command's reply, login included

	wordCost     = 64  // per word, the empty word that ends a sentence included
	sentenceCost = 512 // per sentence end
)

// ErrReplyTooLarge reports a reply over maxWord or maxReply, or one whose
// framing cannot be followed.
var ErrReplyTooLarge = errors.New("Balasan router terlalu besar")

// limitedConn sits between the connection and go-routeros, below the
// library's own buffering, and follows the RouterOS word framing on the raw
// byte stream: a length prefix of one to five bytes, then that many bytes.
// It refuses a prefix over maxWord before passing on its last byte, so the
// library never parses the length, and it counts the bytes of each command.
// A refusal is final: the connection is to be closed.
type limitedConn struct {
	io.ReadWriteCloser
	maxWord, budget int64

	mu     sync.Mutex // Read may run on a goroutine of the library's reader
	err    error
	left   int64 // budget left for this command, in bytes and word and sentence costs
	need   int   // prefix bytes still to come; 0 at a word boundary or in a body
	length int64 // the length decoded so far, then the body bytes still to come
}

func limitReplies(rwc io.ReadWriteCloser, maxWord, budget int64) *limitedConn {
	return &limitedConn{ReadWriteCloser: rwc, maxWord: maxWord, budget: budget, left: budget}
}

// Reset gives the next command the whole budget.
func (l *limitedConn) Reset() {
	l.mu.Lock()
	l.left = l.budget
	l.mu.Unlock()
}

func (l *limitedConn) Read(p []byte) (int, error) {
	l.mu.Lock()
	err := l.err
	l.mu.Unlock()
	if err != nil {
		return 0, err
	}
	n, err := l.ReadWriteCloser.Read(p)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err == nil {
		l.err = l.scan(p[:n])
	}
	if l.err != nil {
		return 0, l.err // nothing of this read: it holds the refused prefix
	}
	return n, err
}

// charge takes n from the budget of this command.
func (l *limitedConn) charge(n int64) error {
	if l.left -= n; l.left < 0 {
		return fmt.Errorf("%w: lebih dari %d MiB untuk satu perintah", ErrReplyTooLarge, l.budget>>20)
	}
	return nil
}

// scan follows the framing over b, the next bytes of the stream.
func (l *limitedConn) scan(b []byte) error {
	if err := l.charge(int64(len(b))); err != nil {
		return err
	}
	for len(b) > 0 {
		if l.need == 0 && l.length > 0 { // in a body
			k := min(l.length, int64(len(b)))
			l.length -= k
			b = b[k:]
			continue
		}
		c := b[0]
		b = b[1:]
		if l.need > 0 {
			l.length = l.length<<8 | int64(c)
			if l.need--; l.need > 0 {
				continue
			}
		} else {
			// The forms go-routeros reads (proto.reader.readLength).
			switch {
			case c < 0x80:
				l.length = int64(c)
			case c < 0xC0:
				l.need, l.length = 1, int64(c&0x3F)
			case c < 0xE0:
				l.need, l.length = 2, int64(c&0x1F)
			case c < 0xF0:
				l.need, l.length = 3, int64(c&0x0F)
			case c < 0xF8:
				l.need, l.length = 4, 0
			default:
				return fmt.Errorf("%w: awal kata 0x%02X tidak valid", ErrReplyTooLarge, c)
			}
			if l.need > 0 {
				continue
			}
		}
		// A whole prefix: one more word, and an empty one ends a sentence.
		if l.length > l.maxWord {
			return fmt.Errorf("%w: satu kata %d byte, batas %d", ErrReplyTooLarge, l.length, l.maxWord)
		}
		cost := int64(wordCost)
		if l.length == 0 {
			cost += sentenceCost
		}
		if err := l.charge(cost); err != nil {
			return err
		}
	}
	return nil
}
