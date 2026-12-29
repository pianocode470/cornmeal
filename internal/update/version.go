package update

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
)

// Version is a release version such as v1.2.0, or v1.2.0-test3 for a test
// build.
type Version struct {
	nums [3]int
	test string // what follows the dash, "" for a normal release
}

var versionPattern = regexp.MustCompile(`^v(\d{1,6})\.(\d{1,6})\.(\d{1,6})(?:-([0-9A-Za-z][0-9A-Za-z.]{0,40}))?$`)

// ParseVersion reads a release version. Builds that aren't releases, such as
// "dev" or a commit id, are not versions and never get updates.
func ParseVersion(s string) (Version, bool) {
	m := versionPattern.FindStringSubmatch(s)
	if m == nil {
		return Version{}, false
	}
	var v Version
	for i := range v.nums {
		v.nums[i], _ = strconv.Atoi(m[i+1]) // digits only, so it can't fail
	}
	v.test = m[4]
	return v, true
}

// Test reports whether this is a test build.
func (v Version) Test() bool { return v.test != "" }

// Compare orders versions: -1 when v is older than w, 1 when it is newer.
// A test build is older than the release it leads to.
func (v Version) Compare(w Version) int {
	for i := range v.nums {
		if c := cmp.Compare(v.nums[i], w.nums[i]); c != 0 {
			return c
		}
	}
	switch {
	case v.test == w.test:
		return 0
	case v.test == "":
		return 1
	case w.test == "":
		return -1
	}
	a, b := testParts(v.test), testParts(w.test)
	for i := 0; i < len(a) && i < len(b); i++ {
		if c := compareParts(a[i], b[i]); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(a), len(b))
}

var testPart = regexp.MustCompile(`\d+|[A-Za-z]+`)

// testParts splits "test10" into "test" and "10". Plain semantic versioning
// compares "test10" and "test9" letter by letter and would call test9 newer.
func testParts(s string) []string { return testPart.FindAllString(s, -1) }

func compareParts(a, b string) int {
	aNum, bNum := a[0] <= '9', b[0] <= '9'
	switch {
	case aNum && bNum:
		a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
		if c := cmp.Compare(len(a), len(b)); c != 0 {
			return c
		}
	case aNum:
		return -1
	case bNum:
		return 1
	}
	return cmp.Compare(a, b)
}
