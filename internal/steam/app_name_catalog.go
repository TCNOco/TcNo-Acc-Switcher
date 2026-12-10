package steam

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unsafe"
)

// appNameCatalog is the Steam app catalogue as the process holds it: some 300k
// id -> name pairs, kept for as long as the app runs.
//
// As a map[string]string the same data is ~29 MB of live heap - two string
// headers and a hashed bucket slot per entry, and every name its own
// allocation - and the Go heap is then allowed to grow to about twice that
// before it collects. That made the catalogue most of the switcher's private
// memory while it sat on the home page. Here the ids are one sorted slice and
// the names one string, roughly a quarter of the size, and a lookup is a binary
// search with no allocation.
//
// A catalogue is immutable once built, so one can be shared without a lock.
type appNameCatalog struct {
	ids   []uint32 // ascending, unique
	ends  []uint32 // name i is names[ends[i-1]:ends[i]], with ends[-1] taken as 0
	names string
}

func (c *appNameCatalog) len() int {
	if c == nil {
		return 0
	}
	return len(c.ids)
}

// name returns the catalogue's name for appID, or "" when it has none. A nil
// catalogue knows no names.
func (c *appNameCatalog) name(appID string) string {
	if c.len() == 0 {
		return ""
	}
	id, ok := parseCatalogAppID(appID)
	if !ok {
		return ""
	}
	i, found := slices.BinarySearch(c.ids, id)
	if !found {
		return ""
	}
	return c.nameAt(i)
}

func (c *appNameCatalog) nameAt(i int) string {
	var start uint32
	if i > 0 {
		start = c.ends[i-1]
	}
	return c.names[start:c.ends[i]]
}

// looksValid is the catalogue's form of the check a freshly loaded or
// downloaded map has always had to pass: at least one entry with a name.
func (c *appNameCatalog) looksValid() bool {
	for i := 0; i < c.len(); i++ {
		if strings.TrimSpace(c.nameAt(i)) != "" {
			return true
		}
	}
	return false
}

// parseCatalogAppID reads a Steam app id. Only the canonical decimal form is
// accepted, so "0730" misses here exactly as it would have missed a map keyed
// by "730". Steam app ids are 32-bit.
func parseCatalogAppID(s string) (uint32, bool) {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return 0, false
	}
	return uint32(v), true
}

// appNameCatalogBuilder collects entries in any order. Ids that arrive in
// ascending order, as both wire formats send them, skip the sort.
type appNameCatalogBuilder struct {
	ids      []uint32
	ends     []uint32
	names    []byte
	unsorted bool
}

// newAppNameCatalogBuilder reserves room for entries ids and nameBytes of
// names. Both are estimates; reserving them up front spares the startup load a
// trail of outgrown copies of a multi-megabyte buffer.
func newAppNameCatalogBuilder(entries, nameBytes int) *appNameCatalogBuilder {
	return &appNameCatalogBuilder{
		ids:   make([]uint32, 0, entries),
		ends:  make([]uint32, 0, entries),
		names: make([]byte, 0, nameBytes),
	}
}

func (b *appNameCatalogBuilder) add(id uint32, name []byte) error {
	if uint64(len(b.names))+uint64(len(name)) > math.MaxUint32 {
		return errors.New("steam app name map: names over 4 GiB")
	}
	if n := len(b.ids); n > 0 && id <= b.ids[n-1] {
		b.unsorted = true
	}
	b.ids = append(b.ids, id)
	b.names = append(b.names, name...)
	b.ends = append(b.ends, uint32(len(b.names)))
	return nil
}

func (b *appNameCatalogBuilder) build() *appNameCatalog {
	if !b.unsorted {
		return &appNameCatalog{ids: b.ids, ends: b.ends, names: ownedBytesToString(b.names)}
	}
	// Stable, so where an id repeats the later entry is the one kept below - the
	// same answer a map would give after assigning both.
	order := make([]int, len(b.ids))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(x, y int) int {
		switch {
		case b.ids[x] < b.ids[y]:
			return -1
		case b.ids[x] > b.ids[y]:
			return 1
		}
		return 0
	})
	out := &appNameCatalog{
		ids:  make([]uint32, 0, len(order)),
		ends: make([]uint32, 0, len(order)),
	}
	names := make([]byte, 0, len(b.names))
	for k, i := range order {
		if k+1 < len(order) && b.ids[order[k+1]] == b.ids[i] {
			continue
		}
		var start uint32
		if i > 0 {
			start = b.ends[i-1]
		}
		names = append(names, b.names[start:b.ends[i]]...)
		out.ids = append(out.ids, b.ids[i])
		out.ends = append(out.ends, uint32(len(names)))
	}
	out.names = ownedBytesToString(names)
	return out
}

// ownedBytesToString hands b over as a string without copying the several
// megabytes of names again, which is the same thing strings.Builder does. The
// caller must drop b and never write to it afterwards; build is the only
// caller and the builder is finished with by then. A buffer reserved well past
// what it ended up holding is trimmed first, since the string would keep the
// whole reservation alive.
func ownedBytesToString(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if cap(b)-len(b) > len(b)/8 {
		b = append([]byte(nil), b...)
	}
	return unsafe.String(unsafe.SliceData(b), len(b))
}

// newAppNameCatalog builds a catalogue from a map. Keys that are not a Steam app
// id are dropped: no lookup could reach them.
func newAppNameCatalog(m map[string]string) *appNameCatalog {
	b := newAppNameCatalogBuilder(len(m), 0)
	for k, v := range m {
		if id, ok := parseCatalogAppID(k); ok {
			_ = b.add(id, []byte(v))
		}
	}
	return b.build()
}

// decodeAppNameCatalogJSON reads the {"<app id>": "<name>", ...} object that
// AppIdsUser.json and the JSON mirror hold, straight into a catalogue. Streaming
// the tokens keeps the ~300k throwaway key and value strings that unmarshalling
// into a map would make off the heap, and lets the ~11 MB cache file be read
// from disk in pieces rather than whole. sizeHint is the input's length in
// bytes, or 0 when unknown.
//
// It accepts what encoding/json's Unmarshal into a map[string]string accepted:
// duplicate keys (the last wins), invalid UTF-8 (mangled to U+FFFD) and null
// values (read as ""). Keys that are not a Steam app id are skipped.
func decodeAppNameCatalogJSON(r io.Reader, sizeHint int) (*appNameCatalog, error) {
	dec := jsontext.NewDecoder(r,
		jsontext.AllowDuplicateNames(true),
		jsontext.AllowInvalidUTF8(true),
	)
	tok, err := dec.ReadToken()
	if err != nil {
		return nil, err
	}
	if tok.Kind() != '{' {
		return nil, fmt.Errorf("steam app name map: want a JSON object, got %v", tok.Kind())
	}
	// The cache runs ~36 bytes an entry, about half of it the name.
	b := newAppNameCatalogBuilder(sizeHint/36, sizeHint/2)
	var key, name []byte
	for dec.PeekKind() != '}' {
		k, err := dec.ReadValue()
		if err != nil {
			return nil, err
		}
		key, _ = jsontext.AppendUnquote(key[:0], k)
		v, err := dec.ReadValue()
		if err != nil {
			return nil, err
		}
		switch v.Kind() {
		case '"':
			name, _ = jsontext.AppendUnquote(name[:0], v)
		case 'n':
			name = name[:0]
		default:
			return nil, fmt.Errorf("steam app name map: key %q holds a %v, not a string", key, v.Kind())
		}
		id, ok := parseCatalogAppID(string(key))
		if !ok {
			continue
		}
		if err := b.add(id, name); err != nil {
			return nil, err
		}
	}
	if _, err := dec.ReadToken(); err != nil {
		return nil, err
	}
	if _, err := dec.ReadToken(); err != io.EOF {
		return nil, fmt.Errorf("steam app name map: trailing data after the object")
	}
	return b.build(), nil
}

// appendAppNameCatalogJSON writes the catalogue back out in the object form
// decodeAppNameCatalogJSON reads, in id order.
func appendAppNameCatalogJSON(dst []byte, c *appNameCatalog) []byte {
	dst = append(dst, '{')
	for i := 0; i < c.len(); i++ {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = append(dst, '\n', ' ', ' ', '"')
		dst = strconv.AppendUint(dst, uint64(c.ids[i]), 10)
		dst = append(dst, '"', ':', ' ')
		dst, _ = jsontext.AppendQuote(dst, c.nameAt(i))
	}
	if c.len() > 0 {
		dst = append(dst, '\n')
	}
	return append(dst, '}')
}
