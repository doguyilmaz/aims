package analytics

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"math"
	"os"
	"slices"

	"github.com/doguyilmaz/aims/internal/fsx"
)

// A shard is shardMagic, the CRC-32 of the rest, and the streams. Numbers are
// varints. A text is written once and referred to by its position after that.
// Changing what a codec method visits needs a new magic and file name.
const shardMagic = "aims index 3\n"

var errShard = errors.New("unreadable analytics shard")

// codec writes a shard or reads one back. Each field is visited in one place
// for both directions, so they cannot disagree.
type codec struct {
	reading bool
	data    []byte // what is written, or what is left to read
	source  string // the whole shard being read, which its texts share
	seen    map[string]int64
	texts   []string
	err     error
}

func (c *codec) number(v *int64) {
	if !c.reading {
		c.data = binary.AppendVarint(c.data, *v)
		return
	}
	n, size := binary.Varint(c.data)
	if size <= 0 {
		c.err, c.data = errShard, nil
		return
	}
	*v, c.data = n, c.data[size:]
}

func (c *codec) numbers(vs ...*int64) {
	for _, v := range vs {
		c.number(v)
	}
}

func (c *codec) count(vs ...*int) {
	for _, v := range vs {
		n := int64(*v)
		c.number(&n)
		*v = int(n)
	}
}

func (c *codec) flags(vs ...*bool) {
	var bits int64
	for i, v := range vs {
		if *v {
			bits |= 1 << i
		}
	}
	c.number(&bits)
	for i, v := range vs {
		*v = bits&(1<<i) != 0
	}
}

func (c *codec) amount(v *float64) {
	bits := int64(math.Float64bits(*v))
	c.number(&bits)
	*v = math.Float64frombits(uint64(bits))
}

// length is a number of things that each take at least one byte.
func (c *codec) length(n int) int {
	c.count(&n)
	if c.reading && (n < 0 || n > len(c.data)) {
		c.err, c.data = errShard, nil
		return 0
	}
	return n
}

func (c *codec) text(vs ...*string) {
	for _, v := range vs {
		if !c.reading {
			at, ok := c.seen[*v]
			if !ok {
				at = int64(len(c.seen))
				c.seen[*v] = at
			}
			c.number(&at)
			if !ok {
				c.length(len(*v))
				c.data = append(c.data, *v...)
			}
			continue
		}
		var at int64
		c.number(&at)
		switch {
		case at >= 0 && at < int64(len(c.texts)):
			*v = c.texts[at]
		case at == int64(len(c.texts)) && c.err == nil:
			n := c.length(0)
			start := len(c.source) - len(c.data)
			if c.err != nil {
				return
			}
			*v = c.source[start : start+n]
			c.texts, c.data = append(c.texts, *v), c.data[n:]
		default:
			c.err, c.data = errShard, nil
			return
		}
	}
}

func (c *codec) counts(v *Counts) {
	c.numbers(&v.Input, &v.Read, &v.Write, &v.Output, &v.Reasoning, &v.Hour)
}

func (c *codec) record(r *record) {
	c.numbers(&r.At, &r.Began, &r.Context, &r.Window)
	c.amount(&r.KiroCredits)
	c.counts(&r.Counts)
	c.text(&r.ID, &r.Request, &r.App, &r.Session, &r.Provider, &r.Project, &r.Model, &r.Kind, &r.Turn, &r.Parent)
	c.flags(&r.Agent, &r.UnknownTTL, &r.MissingCache, &r.Copied)
}

func (c *codec) cursor(v *cursor) {
	c.text(&v.App, &v.Session, &v.Project, &v.Model, &v.Turn, &v.Parent, &v.StartedTurn, &v.LastTurn, &v.ForkedFrom)
	c.counts(&v.Last)
	c.numbers(&v.LastAt, &v.ForkAt, &v.Epoch)
	c.flags(&v.Rebase, &v.Have, &v.Agent, &v.Fork, &v.Ledger, &v.PendingRequest)
}

func (c *codec) stream(s *stream) {
	c.text(&s.Provider, &s.Registration, &s.Guard, &s.Identity)
	c.numbers(&s.LastSkipped, &s.Offset, &s.Size, &s.Modified)
	c.count(&s.Skipped, &s.UnverifiedAgy, &s.UnmeasuredKiro, &s.Parser)
	c.cursor(&s.cursor)
	prior := s.Prior != nil
	c.flags(&s.Incomplete, &prior)
	n := c.length(len(s.Rows))
	if c.reading {
		s.Rows = make([]record, n)
	}
	for i := range s.Rows {
		if c.err != nil {
			return
		}
		c.record(&s.Rows[i])
	}
	if !prior || c.err != nil {
		return
	}
	if c.reading {
		s.Prior = &stream{}
	}
	c.stream(s.Prior)
}

func encodeShard(chunk index) []byte {
	c := codec{seen: map[string]int64{}}
	c.length(len(chunk))
	for id, s := range chunk {
		c.text(&id)
		c.stream(s)
	}
	return sealed(c.data)
}

func sealed(streams []byte) []byte {
	head := binary.LittleEndian.AppendUint32([]byte(shardMagic), crc32.ChecksumIEEE(streams))
	return slices.Concat(head, streams)
}

func decodeShard(b []byte) (index, error) {
	head := len(shardMagic) + crc32.Size
	if len(b) < head || string(b[:len(shardMagic)]) != shardMagic ||
		binary.LittleEndian.Uint32(b[len(shardMagic):]) != crc32.ChecksumIEEE(b[head:]) {
		return nil, errShard
	}
	c := codec{reading: true, data: b[head:], source: string(b[head:])}
	chunk := index{}
	for range c.length(0) {
		id, s := "", &stream{}
		c.text(&id)
		c.stream(s)
		if c.err != nil {
			return nil, c.err
		}
		chunk[id] = s
	}
	if c.err != nil || len(c.data) > 0 {
		return nil, errShard
	}
	return chunk, nil
}

func readShard(file string) (index, error) {
	f, err := os.Lstat(path(file))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil || !f.Mode().IsRegular() {
		return nil, errShard
	}
	b, err := os.ReadFile(path(file))
	if err != nil {
		return nil, errShard
	}
	return decodeShard(b)
}

func writeShard(file string, chunk index) error {
	return fsx.WritePrivateFile(path(file), encodeShard(chunk))
}
