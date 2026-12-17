package secret

import "testing"

func newBox(t *testing.T) *Box {
	t.Helper()
	b, err := New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBoxRoundTrip(t *testing.T) {
	b := newBox(t)
	s1, err := b.Seal([]byte("public"))
	if err != nil {
		t.Fatal(err)
	}
	s2, _ := b.Seal([]byte("public"))
	if s1 == s2 {
		t.Fatal("two seals of same plaintext must differ")
	}
	got, err := b.Open(s1)
	if err != nil || string(got) != "public" {
		t.Fatalf("open = %q, %v", got, err)
	}
}

func TestBoxTamper(t *testing.T) {
	b := newBox(t)
	s, _ := b.Seal([]byte("public"))
	bs := []byte(s)
	// flip a character in the middle of the base64 payload
	i := len(bs) / 2
	if bs[i] == 'A' {
		bs[i] = 'B'
	} else {
		bs[i] = 'A'
	}
	if _, err := b.Open(string(bs)); err == nil {
		t.Fatal("tampered ciphertext must not open")
	}
}

func TestNewRejectsBadKey(t *testing.T) {
	if _, err := New(make([]byte, 16)); err == nil {
		t.Fatal("expected error")
	}
}
