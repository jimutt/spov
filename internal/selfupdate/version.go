// Package selfupdate replaces a spov installed by install.sh with a
// verified release: it reads which release is the latest, fetches one,
// checks its signature and checksum, and swaps the binary. It is the
// only package that imports sigstore-go (a depguard rule).
package selfupdate

import (
	"regexp"
	"strings"
)

// versionRule is DL-136's: N.N.N with an optional -prerelease of
// letters, digits, dots and hyphens.
var versionRule = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)

// ValidVersion reports whether v may reach a URL or a file name.
//
// @decision(DL-136)
func ValidVersion(v string) bool { return versionRule.MatchString(v) }

// IsRelease reports whether v is a published release's version: one
// DL-136's rule takes that is not a goreleaser snapshot.
//
// @decision(DL-199)
func IsRelease(v string) bool {
	return ValidVersion(v) && !strings.Contains(v, "-SNAPSHOT")
}

// Compare orders two versions DL-136's rule takes as semantic versions
// order them: by major, minor and patch, then a release above any of
// its prereleases, then the prereleases identifier by identifier.
//
// @decision(DL-198) @decision(DL-199)
func Compare(a, b string) int {
	an, apre := split(a)
	bn, bpre := split(b)
	for i := range an {
		if c := compareNumeric(an[i], bn[i]); c != 0 {
			return c
		}
	}
	switch {
	case apre == bpre:
		return 0
	case apre == "":
		return 1
	case bpre == "":
		return -1
	}
	ai, bi := strings.Split(apre, "."), strings.Split(bpre, ".")
	for i := 0; i < len(ai) && i < len(bi); i++ {
		if c := compareIdentifier(ai[i], bi[i]); c != 0 {
			return c
		}
	}
	return compareInt(len(ai), len(bi))
}

func split(v string) ([3]string, string) {
	core, pre, _ := strings.Cut(v, "-")
	var out [3]string
	copy(out[:], strings.SplitN(core, ".", 3))
	return out, pre
}

// compareNumeric compares two runs of digits of any length.
func compareNumeric(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if c := compareInt(len(a), len(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

func compareIdentifier(a, b string) int {
	an, bn := digits(a), digits(b)
	switch {
	case an && bn:
		return compareNumeric(a, b)
	case an:
		return -1
	case bn:
		return 1
	}
	return strings.Compare(a, b)
}

func digits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func compareInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
