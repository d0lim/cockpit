package mask

import (
	"encoding/base64"
	"errors"
	"io"
	"net/url"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/ports/porttest"
)

var finderMutations = []porttest.Mutation{
	{"the finder looks for every encoded form of a value", "keep only the raw value in needles", "red: the base64, query and JSON forms of the planted value are not found", "TestTheFinderFindsAPlantedValueInEveryEncodedFormAndPassesTextWithoutOne"},
	{"windows overlap by the longest needle less one byte", "set keep to 0 in Finder.In", "red: the value across the window boundary is not found", "TestTheFinderFindsAValueThatStraddlesTheWindowBoundary"},
	{"the finder looks for values only, never the patterns", "make Finder.holds report m.Mask(text) != text of a masker with the default rules", "red: the text that only the patterns match is found", "TestTheFinderIgnoresTheRedactionPatternsAndValuesBelowTheMinimum"},
	{"a read error is an error, not a clean file", "return false, nil on any read error in Finder.In", "red: the reader that fails reads as clean", "TestTheFinderReturnsTheErrorOfAReaderItCannotReadToTheEnd"},
	{"a stream cut short is an error, not a clean end", "return false, nil when fill ends with io.ErrUnexpectedEOF in Finder.In", "red: the reader that ends with io.ErrUnexpectedEOF reads as clean", "TestTheFinderReturnsAnErrorForAStreamCutShortAndReadsAPlainEndAsClean"},
}

func TestFinderMutationRecordMatchesTestsInThisFileBothWays(t *testing.T) {
	porttest.AssertMutationRecord(t, "finder_test.go", finderMutations)
}

const plantedCredential = `PLANTED-cache/value+"q"`

func plantedFinder(t *testing.T, patterns ...string) (*Masker, Finder) {
	t.Helper()
	m, err := New(Options{Mode: Hub, Known: []string{plantedCredential, "short"}, Patterns: patterns})
	if err != nil {
		t.Fatal(err)
	}
	return m, m.Finder()
}

func found(t *testing.T, f Finder, text string) bool {
	t.Helper()
	hit, err := f.In(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	return hit
}

func TestTheFinderFindsAPlantedValueInEveryEncodedFormAndPassesTextWithoutOne(t *testing.T) {
	_, f := plantedFinder(t)
	if found(t, f, `{"layer":"a clean layer","digest":"sha256:0123"}`) {
		t.Fatal("canary: clean text is found")
	}
	forms := []string{
		plantedCredential,
		base64.StdEncoding.EncodeToString([]byte(plantedCredential)),
		base64.RawURLEncoding.EncodeToString([]byte(plantedCredential)),
		url.QueryEscape(plantedCredential),
		`PLANTED-cache/value+\"q\"`,
	}
	hits := 0
	for _, form := range forms {
		if found(t, f, "ENV TOKEN="+form+"\n") {
			hits++
		} else {
			t.Errorf("the form %q is not found", form)
		}
	}
	if hits != 5 {
		t.Fatalf("%d of 5 forms found", hits)
	}
}

func TestTheFinderFindsAValueThatStraddlesTheWindowBoundary(t *testing.T) {
	_, f := plantedFinder(t)
	for _, at := range []int{findWindow - 7, findWindow - 1, findWindow + 3, 3*findWindow - 11} {
		text := strings.Repeat("x", at) + plantedCredential + strings.Repeat("y", 64)
		if !found(t, f, text) {
			t.Errorf("the value at byte %d is not found", at)
		}
		if found(t, f, strings.Repeat("x", at)+plantedCredential[:len(plantedCredential)-1]+strings.Repeat("y", 64)) {
			t.Errorf("the value cut by one byte at byte %d is found", at)
		}
	}
}

func TestTheFinderIgnoresTheRedactionPatternsAndValuesBelowTheMinimum(t *testing.T) {
	m, f := plantedFinder(t, "toy_[A-Za-z0-9]{24}")
	text := "password=hunter2hunter2\nAuthorization: Bearer abcdefghijklmnop\ntoy_abcdefghijklmnopqrstuvwx\nshort\n" +
		"-----BEGIN PRIVATE KEY-----\nMIIBVQIBADANBgkqhkiG9w0BAQEFAASCAT8wggE7AgEAAkEA\n-----END PRIVATE KEY-----\n"
	if m.Mask(text) == text {
		t.Fatal("canary: the run masker leaves the pattern text as it is")
	}
	if found(t, f, text) {
		t.Fatal("text that only the patterns match is found")
	}
	if !found(t, f, text+plantedCredential) {
		t.Fatal("canary: the planted value after the pattern text is not found")
	}
	if empty := (Finder{}); found(t, empty, text+plantedCredential) {
		t.Fatal("a finder without values finds something")
	}
}

type failingReader struct{ sent bool }

var errBrokenRead = errors.New("broken read")

func (r *failingReader) Read(p []byte) (int, error) {
	if r.sent {
		return 0, errBrokenRead
	}
	r.sent = true
	return copy(p, "a clean start"), nil
}

func TestTheFinderReturnsTheErrorOfAReaderItCannotReadToTheEnd(t *testing.T) {
	_, f := plantedFinder(t)
	hit, err := f.In(io.MultiReader(strings.NewReader("clean"), strings.NewReader(plantedCredential)))
	if err != nil || !hit {
		t.Fatalf("canary: a reader in two parts reads %v, %v", hit, err)
	}
	hit, err = f.In(&failingReader{})
	if !errors.Is(err, errBrokenRead) || hit {
		t.Fatalf("a failing reader reads %v, %v", hit, err)
	}
}

type endingReader struct {
	sent bool
	end  error
}

func (r *endingReader) Read(p []byte) (int, error) {
	if r.sent {
		return 0, r.end
	}
	r.sent = true
	return copy(p, "a clean start"), nil
}

func TestTheFinderReturnsAnErrorForAStreamCutShortAndReadsAPlainEndAsClean(t *testing.T) {
	_, f := plantedFinder(t)
	hit, err := f.In(&endingReader{end: io.EOF})
	if err != nil || hit {
		t.Fatalf("canary: a reader that ends with io.EOF reads %v, %v", hit, err)
	}
	hit, err = f.In(&endingReader{end: io.ErrUnexpectedEOF})
	if !errors.Is(err, io.ErrUnexpectedEOF) || hit {
		t.Fatalf("a reader cut short reads %v, %v", hit, err)
	}
}
