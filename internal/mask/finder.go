package mask

import (
	"io"
	"strings"
)

const findWindow = 1 << 20

type Finder struct {
	found   *strings.Replacer
	longest int
}

func (m *Masker) Finder() Finder {
	if len(m.needles) == 0 {
		return Finder{}
	}
	pairs := make([]string, 0, 2*len(m.needles))
	for _, x := range m.needles {
		pairs = append(pairs, x, "")
	}
	return Finder{found: strings.NewReplacer(pairs...), longest: len(m.needles[0])}
}

type byteCount int

func (c *byteCount) Write(p []byte) (int, error) {
	*c += byteCount(len(p))
	return len(p), nil
}

func (c *byteCount) WriteString(s string) (int, error) {
	*c += byteCount(len(s))
	return len(s), nil
}

func (f Finder) holds(text string) bool {
	var kept byteCount
	_, _ = f.found.WriteString(&kept, text)
	return int(kept) != len(text)
}

func fill(r io.Reader, buf []byte) (int, error) {
	n := 0
	for n < len(buf) {
		m, err := r.Read(buf[n:])
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

func (f Finder) In(r io.Reader) (bool, error) {
	if f.found == nil {
		return false, nil
	}
	keep := f.longest - 1
	buf := make([]byte, keep+findWindow)
	carried := 0
	for {
		n, err := fill(r, buf[carried:])
		window := buf[:carried+n]
		if n > 0 && f.holds(string(window)) {
			return true, nil
		}
		if err == io.EOF {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		carried = min(keep, len(window))
		copy(buf, window[len(window)-carried:])
	}
}
