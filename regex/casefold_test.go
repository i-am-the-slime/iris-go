package regex

import (
	"bufio"
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestTheCanonicalCharacterOfEveryCodeUnitIsJavaScripts(t *testing.T) {
	file, err := os.Open("testdata/js_canonical_case.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	expected := map[rune]rune{}
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		if line := lines.Text(); !strings.HasPrefix(line, "#") {
			fields := strings.Fields(line)
			unit, _ := strconv.ParseInt(fields[0], 16, 32)
			canonical, _ := strconv.ParseInt(fields[1], 16, 32)
			expected[rune(unit)] = rune(canonical)
		}
	}
	for r := rune(0); r <= 0xFFFF; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			continue
		}
		want, changes := expected[r]
		if !changes {
			want = r
		}
		if got := jsCanonical(r); got != want {
			t.Errorf("jsCanonical(%U) = %U, JavaScript's is %U", r, got, want)
		}
	}
}

func TestCaseInsensitivePatternsMatchWhatJavaScriptMatches(t *testing.T) {
	data, err := os.ReadFile("testdata/js_case_insensitive_matches.json")
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct {
		Cases []struct {
			Source string    `json:"source"`
			Flags  string    `json:"flags"`
			Text   string    `json:"text"`
			All    *[]string `json:"all"`
			Search int       `json:"search"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &recorded); err != nil {
		t.Fatal(err)
	}
	for _, c := range recorded.Cases {
		global := mustCompile(t, c.Source, c.Flags+"g")
		all := Match(func(s string) string { return s }, func(m []string) *[]string { return &m }, "", nil, global, c.Text)
		if !reflect.DeepEqual(all, c.All) {
			t.Errorf("%q.match(/%s/%sg) = %v, JavaScript's is %v", c.Text, c.Source, c.Flags, deref(all), deref(c.All))
		}
		if got := searched(Search(mustCompile(t, c.Source, c.Flags), c.Text)); got != c.Search {
			t.Errorf("%q.search(/%s/%s) = %d, JavaScript's is %d", c.Text, c.Source, c.Flags, got, c.Search)
		}
	}
}

func deref(matches *[]string) any {
	if matches == nil {
		return nil
	}
	return *matches
}
