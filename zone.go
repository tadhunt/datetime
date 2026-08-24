package datetime

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

// Zone is a named IANA time zone.
//
// The zero Zone means the zone is unknown. Any other Zone comes from LoadZone,
// so a non-zero Zone always names a real zone, never a fixed offset and never
// the host's ambient zone.
//
// It is deliberately not comparable: == and != are compile errors. Use Equal to
// compare two zones, and IsZero to test for the unknown one. == would compare
// the resolved *time.Location alongside the name, which is not the identity —
// see DateTime.Equal.
//
// This is the one type in the package that says so itself. DateTime, Range and
// Parts are not comparable because they hold a Zone, directly or otherwise.
type Zone struct {
	_    [0]func() // == is a compile error here and wherever a Zone is held; use Equal
	name string
	loc  *time.Location
}

// LoadZone resolves an IANA time zone name such as "America/Denver".
//
// The name is taken as given. It is not trimmed, so " UTC " is not a zone name:
// finding where a name begins and ends belongs to whatever produced the text, and
// for parsed text that is the ZoneParser.
//
// The name is kept verbatim: LoadZone("US/Mountain") yields a Zone named
// "US/Mountain", not "America/Denver", though tzdata records them as the same
// zone. Link names are not canonicalized, so the two spellings are distinct
// identities. See In, which compares them.
//
// It rejects "" and "Local", which time.LoadLocation maps to UTC and to the
// host's zone.
func LoadZone(name string) (Zone, error) {
	switch {
	case name == "":
		return Zone{}, fmt.Errorf("datetime: timezone required, got an empty name")
	case strings.EqualFold(name, "Local"):
		return Zone{}, fmt.Errorf("datetime: timezone %q is ambiguous: it resolves to whichever zone the host is in", name)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return Zone{}, fmt.Errorf("datetime: timezone not recognized: %q", name)
	}
	return Zone{name: name, loc: loc}, nil
}

// LoadZonePrefix is the default ZoneParser. It takes the text up to the first
// Unicode space, or all of it when there is none, resolves that with LoadZone,
// and reports its length.
//
// Whitespace is the only thing it assumes about a zone name. Nothing is assumed
// about which characters a name may hold, so a name tzdata adds later, or one a
// custom ZONEINFO supplies, cannot fall outside it.
//
// Note the two whitespace rules the format uses, and that they are deliberately
// different. What separates one element from the next is a literal space or tab,
// fixed by grammar.peg so that a port needs no Unicode tables to find the
// structure. Where the zone ends is the host resolver's business, this being the
// one place the grammar defers to the host anyway, so the host's fuller notion of
// a space applies. A no-break space therefore ends a zone but does not separate a
// date from a time.
//
// It does not try shorter prefixes when the first fails. "UTCx" is a name that
// does not exist, and reporting it as such beats consuming "UTC" and complaining
// about what follows.
//
// A resolver whose vocabulary does include names containing whitespace, "AZ MST"
// among them, has to find its own end and report it.
func LoadZonePrefix(s string) (Zone, int, error) {
	n := strings.IndexFunc(s, unicode.IsSpace)
	if n < 0 {
		n = len(s)
	}
	z, err := LoadZone(s[:n])
	if err != nil {
		return Zone{}, 0, err
	}
	return z, n, nil
}

// Name returns the zone name exactly as it was given to LoadZone. The zero Zone
// returns "".
//
// This string is the zone's identity: it is what gets serialized, what Equal
// compares, and what In compares.
func (z Zone) Name() string { return z.name }

// Equal reports whether z and o are the same zone.
//
// It compares names, so two Zones naming the same zone are equal however each
// was loaded. Since a name is never canonicalized, the two spellings of a linked
// zone are two identities: LoadZone("US/Mountain") does not equal
// LoadZone("America/Denver"). The zero Zone equals only itself.
func (z Zone) Equal(o Zone) bool { return z.name == o.name }

// Location returns the underlying *time.Location, for interoperating with the
// standard library. It is nil for the zero Zone.
func (z Zone) Location() *time.Location { return z.loc }

// IsZero reports whether z is the zero Zone, meaning the zone is unknown.
func (z Zone) IsZero() bool { return z.loc == nil }

// String returns the zone name, or "TBD" when the zone is unknown.
func (z Zone) String() string {
	if z.IsZero() {
		return "TBD"
	}
	return z.name
}
