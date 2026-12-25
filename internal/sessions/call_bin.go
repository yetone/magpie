package sessions

import (
	"encoding/binary"
	"math"
	"sync"
	"time"
)

// Binary codecs for the on-disk session caches (callFrame, callRevisions,
// codexWindow, packIndex). Each stream starts with a 4-byte magic whose first
// byte is 0x00, which can never start a valid encoding/gob message (every gob
// message begins with a positive length). Legacy gob files remain readable via
// fallback decoders so upgrading needs no cache rebuild or version bump.
const (
	binMagicCallFrame     = "\x00MC1"
	binMagicCallRevisions = "\x00MR1"
	binMagicCodexWindow   = "\x00MW1"
	binMagicPackIndex     = "\x00MP1"

	binPoolCap = 4 << 20
)

var binEncodePool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 4096)
		return &b
	},
}

func getBinBuf() *[]byte {
	bp := binEncodePool.Get().(*[]byte)
	*bp = (*bp)[:0]
	return bp
}

func putBinBuf(bp *[]byte) {
	if cap(*bp) <= binPoolCap {
		*bp = (*bp)[:0]
		binEncodePool.Put(bp)
	}
}

func hasBinMagic(data []byte, magic string) bool {
	return len(data) >= 4 && string(data[:4]) == magic
}

type binWriter struct {
	b []byte
}

func (w *binWriter) u8(v uint8) {
	w.b = append(w.b, v)
}

func (w *binWriter) uvar(v uint64) {
	w.b = binary.AppendUvarint(w.b, v)
}

func (w *binWriter) svar(v int64) {
	w.b = binary.AppendVarint(w.b, v)
}

func (w *binWriter) str(s string) {
	w.uvar(uint64(len(s)))
	w.b = append(w.b, s...)
}

func (w *binWriter) bytesOpt(p []byte) {
	if p == nil {
		w.uvar(0)
		return
	}
	w.uvar(uint64(len(p)) + 1)
	w.b = append(w.b, p...)
}

func (w *binWriter) sliceLen(n int, isNil bool) {
	if isNil {
		w.uvar(0)
		return
	}
	w.uvar(uint64(n) + 1)
}

func (w *binWriter) tm(t time.Time) bool {
	if t.IsZero() && t.Location() == time.UTC {
		w.u8(0)
		return true
	}
	if t.Location() == time.UTC {
		w.u8(1)
		w.b = binary.LittleEndian.AppendUint64(w.b, uint64(t.Unix()))
		w.b = binary.LittleEndian.AppendUint32(w.b, uint32(t.Nanosecond()))
		return true
	}
	var scratch [32]byte
	raw, err := t.AppendBinary(scratch[:0])
	if err != nil {
		return false
	}
	w.u8(2)
	w.uvar(uint64(len(raw)))
	w.b = append(w.b, raw...)
	return true
}

func (w *binWriter) tokens(t Tokens) {
	w.svar(int64(t.Input))
	w.svar(int64(t.Output))
	w.svar(int64(t.CacheRead))
	w.svar(int64(t.CacheWrite))
	w.svar(int64(t.CacheWrite1h))
}

func (w *binWriter) cxUsage(u cxUsage) {
	w.u8(u.Known)
	w.svar(int64(u.Input))
	w.svar(int64(u.Cached))
	w.svar(int64(u.CacheWrite))
	w.svar(int64(u.Output))
	w.svar(int64(u.Reasoning))
}

func (w *binWriter) cxUsagePtr(u *cxUsage) {
	if u == nil {
		w.u8(0)
		return
	}
	w.u8(1)
	w.cxUsage(*u)
}

func (w *binWriter) codexContribution(c codexContribution) bool {
	var flags uint8
	if c.ThreadIDConflict {
		flags |= 1 << 0
	}
	if c.Compaction {
		flags |= 1 << 1
	}
	if c.Total != nil {
		flags |= 1 << 2
	}
	if c.CountTotal != nil {
		flags |= 1 << 3
	}
	if c.ExpectedCount != nil {
		flags |= 1 << 4
	}
	w.u8(flags)
	w.str(c.ResponseID)
	w.str(c.Session)
	w.str(c.ThreadID)
	w.str(c.Turn)
	w.str(c.Model)
	w.svar(int64(c.Epoch))
	if !w.tm(c.At) || !w.tm(c.Updated) {
		return false
	}
	w.cxUsage(c.Usage)
	if c.Total != nil {
		w.cxUsage(*c.Total)
	}
	if c.CountTotal != nil {
		w.cxUsage(*c.CountTotal)
	}
	w.svar(int64(c.CountEpoch))
	if c.ExpectedCount != nil {
		w.cxUsage(*c.ExpectedCount)
	}
	return true
}

func (w *binWriter) codexUsageState(s *codexUsageState) bool {
	w.svar(int64(s.Pending))
	w.sliceLen(len(s.Entries), s.Entries == nil)
	for i := range s.Entries {
		if !w.codexContribution(s.Entries[i]) {
			return false
		}
	}
	w.sliceLen(len(s.Intervals), s.Intervals == nil)
	for k, vs := range s.Intervals {
		if k.Valid {
			w.u8(1)
		} else {
			w.u8(0)
		}
		w.str(k.Session)
		w.svar(int64(k.Epoch))
		w.svar(int64(k.TotalInput))
		w.svar(int64(k.TotalOutput))
		w.svar(int64(k.Input))
		w.svar(int64(k.Output))
		w.sliceLen(len(vs), vs == nil)
		for _, v := range vs {
			w.svar(int64(v))
		}
	}
	w.sliceLen(len(s.Responses), s.Responses == nil)
	for k, v := range s.Responses {
		w.str(k)
		w.svar(int64(v))
	}
	w.cxUsagePtr(s.High)
	if !w.tm(s.HighAt) {
		return false
	}
	w.svar(int64(s.Epoch))
	w.str(s.Session)
	w.str(s.Turn)
	w.sliceLen(len(s.Models), s.Models == nil)
	for k, v := range s.Models {
		w.str(k)
		w.str(v)
	}
	w.svar(int64(s.Conflicts))
	w.sliceLen(len(s.Compactions), s.Compactions == nil)
	for k, v := range s.Compactions {
		w.str(k)
		if !w.codexContribution(v) {
			return false
		}
	}
	w.sliceLen(len(s.CounterBases), s.CounterBases == nil)
	for i := range s.CounterBases {
		cb := s.CounterBases[i]
		if cb.Confirmed {
			w.u8(1)
		} else {
			w.u8(0)
		}
		w.str(cb.Session)
		w.svar(int64(cb.Epoch))
		if !w.tm(cb.At) || !w.tm(cb.PreviousAt) {
			return false
		}
		w.cxUsage(cb.Base)
		w.cxUsage(cb.Start)
	}
	if !w.tm(s.SnapshotAt) {
		return false
	}
	w.str(s.SnapshotThread)
	w.cxUsagePtr(s.SnapshotTotal)
	w.cxUsagePtr(s.SnapshotOffset)
	w.sliceLen(len(s.Copied), s.Copied == nil)
	for k, v := range s.Copied {
		w.cxUsage(k.Total)
		w.cxUsage(k.Last)
		if v {
			w.u8(1)
		} else {
			w.u8(0)
		}
	}
	w.sliceLen(len(s.CopiedTurns), s.CopiedTurns == nil)
	for k, v := range s.CopiedTurns {
		w.str(k)
		if v {
			w.u8(1)
		} else {
			w.u8(0)
		}
	}
	return true
}

func (w *binWriter) claudeUsageVersion(v claudeUsageVersion) bool {
	if !w.tm(v.At) {
		return false
	}
	w.str(v.Model)
	w.tokens(v.Tokens)
	return true
}

func appendCallFrameBin(dst []byte, f *callFrame) ([]byte, bool) {
	w := binWriter{b: append(dst, binMagicCallFrame...)}
	st := &f.State
	var flags uint8
	if f.More {
		flags |= 1 << 0
	}
	if st.PiOn {
		flags |= 1 << 1
	}
	if st.PiHeader {
		flags |= 1 << 2
	}
	if st.PiStepTimes {
		flags |= 1 << 3
	}
	if st.GrokOn {
		flags |= 1 << 4
	}
	if st.BuddyOn {
		flags |= 1 << 5
	}
	w.u8(flags)
	w.svar(int64(f.Calls))
	w.str(st.ContentHash)
	w.svar(st.Size)
	w.svar(st.Mod)
	w.svar(st.Off)
	w.str(st.Head)
	w.svar(int64(st.HeadSize))
	w.str(st.Path)
	w.str(st.Agent)
	w.svar(int64(st.Parser))
	w.svar(st.At)
	w.svar(st.End)
	w.svar(st.AsstEnd)
	w.str(st.Session)
	w.str(st.Requested)
	if !w.tm(st.LastUser) || !w.tm(st.LastAsst) {
		return nil, false
	}
	w.bytesOpt(st.Dsh)
	if st.PiOn || st.PiCwd != "" || !st.PiSince.IsZero() || st.PiSince.Location() != time.UTC || st.PiProvider != "" || st.PiModel != "" {
		w.u8(1)
		w.str(st.PiCwd)
		if !w.tm(st.PiSince) {
			return nil, false
		}
		w.str(st.PiProvider)
		w.str(st.PiModel)
	} else {
		w.u8(0)
	}
	if st.GrokOn || !st.GrokSince.IsZero() || st.GrokSince.Location() != time.UTC || st.GrokModel != "" || st.GrokAsked != "" {
		w.u8(1)
		if !w.tm(st.GrokSince) {
			return nil, false
		}
		w.str(st.GrokModel)
		w.str(st.GrokAsked)
	} else {
		w.u8(0)
	}
	if st.BuddyOn || st.BuddyLast != "" || st.BuddyModelsStamp != "" {
		w.u8(1)
		w.str(st.BuddyLast)
		w.str(st.BuddyModelsStamp)
	} else {
		w.u8(0)
	}
	w.sliceLen(len(f.Strings), f.Strings == nil)
	for _, s := range f.Strings {
		w.str(s)
	}
	w.sliceLen(len(f.Patches), f.Patches == nil)
	for i := range f.Patches {
		p := &f.Patches[i]
		c := &p.Call
		hasStrs := c.ResponseID != "" || c.Agent != "" || c.Session != "" || c.ThreadID != "" ||
			c.Model != "" || c.Requested != "" || c.Effort != "" || c.RequestID != "" ||
			c.Upstream != "" || c.AccountID != "" || c.UserID != "" || c.Error != "" ||
			c.ErrorText != "" || c.Cwd != "" || c.File != "" || c.Msg != ""
		var pf uint8
		if c.Compaction {
			pf |= 1 << 0
		}
		if c.Credits != nil {
			pf |= 1 << 1
		}
		if hasStrs {
			pf |= 1 << 2
		}
		if !p.Began.IsZero() || p.Began.Location() != time.UTC {
			pf |= 1 << 3
		}
		if c.Reasoning != 0 || c.CacheWrite1h != 0 {
			pf |= 1 << 4
		}
		if c.TTFT != 0 || c.Millis != 0 || c.Compact != 0 {
			pf |= 1 << 5
		}
		if c.From != 0 || c.To != 0 {
			pf |= 1 << 6
		}
		w.u8(pf)
		w.svar(int64(p.Index))
		if !w.tm(c.Time) {
			return nil, false
		}
		w.svar(int64(c.Input))
		w.svar(int64(c.Output))
		w.svar(int64(c.CacheRead))
		w.svar(int64(c.CacheWrite))
		if pf&(1<<4) != 0 {
			w.svar(int64(c.CacheWrite1h))
			w.svar(int64(c.Reasoning))
		}
		if pf&(1<<5) != 0 {
			w.svar(c.TTFT)
			w.svar(c.Millis)
			w.svar(c.Compact)
		}
		if pf&(1<<6) != 0 {
			w.svar(c.From)
			w.svar(c.To)
		}
		if c.Credits != nil {
			w.b = binary.LittleEndian.AppendUint64(w.b, math.Float64bits(*c.Credits))
		}
		if hasStrs {
			w.str(c.ResponseID)
			w.str(c.Agent)
			w.str(c.Session)
			w.str(c.ThreadID)
			w.str(c.Model)
			w.str(c.Requested)
			w.str(c.Effort)
			w.str(c.RequestID)
			w.str(c.Upstream)
			w.str(c.AccountID)
			w.str(c.UserID)
			w.str(c.Error)
			w.str(c.ErrorText)
			w.str(c.Cwd)
			w.str(c.File)
			w.str(c.Msg)
		}
		var tmask uint16
		for j, id := range p.Text {
			if id != 0 {
				tmask |= 1 << j
			}
		}
		w.b = binary.LittleEndian.AppendUint16(w.b, tmask)
		for j, id := range p.Text {
			if tmask&(1<<j) != 0 {
				w.uvar(uint64(id))
			}
		}
		if pf&(1<<3) != 0 {
			if !w.tm(p.Began) {
				return nil, false
			}
		}
	}
	return w.b, true
}

func appendCallRevisionsBin(dst []byte, r *callRevisions) ([]byte, bool) {
	w := binWriter{b: append(dst, binMagicCallRevisions...)}
	w.svar(r.Off)
	w.str(r.ContentHash)
	w.svar(r.CompactMs)
	w.svar(int64(r.CXVersion))
	w.sliceLen(len(r.Window), r.Window == nil)
	for _, e := range r.Window {
		w.str(e.Key)
		if e.M == nil {
			w.u8(0)
			continue
		}
		m := e.M
		var mf uint8 = 1
		if m.Usage != nil {
			mf |= 1 << 1
		}
		if m.Replied {
			mf |= 1 << 2
		}
		w.u8(mf)
		w.str(m.Request)
		if m.Usage != nil {
			if !w.claudeUsageVersion(*m.Usage) {
				return nil, false
			}
		}
		if !w.tm(m.Updated) {
			return nil, false
		}
		w.sliceLen(len(m.Previous), m.Previous == nil)
		for _, pv := range m.Previous {
			if !w.claudeUsageVersion(pv) {
				return nil, false
			}
		}
		w.str(m.ReplyDay)
		w.sliceLen(len(m.Tools), m.Tools == nil)
		for i := range m.Tools {
			tu := &m.Tools[i].Use
			w.str(m.Tools[i].ID)
			if !w.tm(tu.At) || !w.tm(tu.Updated) {
				return nil, false
			}
			w.str(tu.Name)
			w.str(tu.Skill)
			w.sliceLen(len(tu.Previous), tu.Previous == nil)
			for _, tp := range tu.Previous {
				w.str(tp.Name)
				w.str(tp.Skill)
			}
		}
		w.svar(int64(m.Call))
		if !w.tm(m.Began) {
			return nil, false
		}
		w.sliceLen(len(m.Blocks), m.Blocks == nil)
		for _, id := range m.Blocks {
			w.str(id)
			w.u8(1) // seen: they were a set by id once
		}
	}
	if r.CX == nil {
		w.u8(0)
		return w.b, true
	}
	cx := r.CX
	var cf uint8 = 1
	if cx.Meta {
		cf |= 1 << 1
	}
	if cx.Answering {
		cf |= 1 << 2
	}
	if cx.Usage != nil {
		cf |= 1 << 3
	}
	w.u8(cf)
	w.str(cx.Session)
	w.str(cx.ThreadID)
	w.str(cx.Cwd)
	w.str(cx.Model)
	w.str(cx.Effort)
	w.str(cx.Turn)
	w.str(cx.Upstream)
	w.str(cx.AccountID)
	w.str(cx.UserID)
	if cx.Usage != nil {
		if !w.codexUsageState(cx.Usage) {
			return nil, false
		}
	}
	w.sliceLen(len(cx.Contexts), cx.Contexts == nil)
	for k, c := range cx.Contexts {
		w.str(k)
		w.str(c.Model)
		w.str(c.Effort)
		w.str(c.Cwd)
		w.str(c.Upstream)
		if !w.tm(c.LastIn) {
			return nil, false
		}
	}
	w.sliceLen(len(cx.Turns), cx.Turns == nil)
	for k, t := range cx.Turns {
		w.str(k)
		if t.Complete {
			w.u8(1)
		} else {
			w.u8(0)
		}
		w.svar(int64(t.N))
		w.svar(int64(t.First))
		w.svar(t.Duration)
		w.svar(t.FirstToken)
	}
	if !w.tm(cx.LastIn) || !w.tm(cx.LastCall) || !w.tm(cx.AskedAt) || !w.tm(cx.Answered) {
		return nil, false
	}
	w.str(cx.AskedTurn)
	w.svar(cx.LastEnd)
	w.sliceLen(len(cx.Timings), cx.Timings == nil)
	for _, tm := range cx.Timings {
		if !w.tm(tm.Input) {
			return nil, false
		}
		w.svar(int64(tm.Previous))
		if !w.tm(tm.End) {
			return nil, false
		}
	}
	w.svar(int64(cx.LastIndex))
	return w.b, true
}

func appendCodexWindowBin(dst []byte, h codexWindowHead, s *codexUsageState) ([]byte, bool) {
	if s == nil {
		return nil, false
	}
	base := len(dst)
	dst = append(dst, binMagicCodexWindow...)
	dst = append(dst, 0, 0, 0, 0) // headLen placeholder
	hw := binWriter{b: dst}
	hw.svar(int64(h.Version))
	hw.svar(int64(h.Parser))
	hw.svar(h.Size)
	hw.svar(h.Off)
	hw.str(h.ContentHash)
	headLen := len(hw.b) - base - 8
	if headLen > 1<<20 {
		return nil, false
	}
	binary.LittleEndian.PutUint32(hw.b[base+4:base+8], uint32(headLen))
	if !hw.codexUsageState(s) {
		return nil, false
	}
	return hw.b, true
}

func appendPackIndexBin(dst []byte, es []packEntry) []byte {
	w := binWriter{b: append(dst, binMagicPackIndex...)}
	w.sliceLen(len(es), es == nil)
	for _, e := range es {
		w.str(e.Path)
		w.svar(e.Off)
		w.svar(e.N)
	}
	return w.b
}

type binReader struct {
	b  []byte
	ok bool
}

func newBinReader(b []byte) binReader {
	return binReader{b: b, ok: true}
}

func (r *binReader) u8() uint8 {
	if !r.ok || len(r.b) == 0 {
		r.ok = false
		return 0
	}
	v := r.b[0]
	r.b = r.b[1:]
	return v
}

func (r *binReader) u16() uint16 {
	if !r.ok || len(r.b) < 2 {
		r.ok = false
		return 0
	}
	v := binary.LittleEndian.Uint16(r.b)
	r.b = r.b[2:]
	return v
}

func (r *binReader) u32() uint32 {
	if !r.ok || len(r.b) < 4 {
		r.ok = false
		return 0
	}
	v := binary.LittleEndian.Uint32(r.b)
	r.b = r.b[4:]
	return v
}

func (r *binReader) u64() uint64 {
	if !r.ok || len(r.b) < 8 {
		r.ok = false
		return 0
	}
	v := binary.LittleEndian.Uint64(r.b)
	r.b = r.b[8:]
	return v
}

func (r *binReader) uvar() uint64 {
	if !r.ok {
		return 0
	}
	v, n := binary.Uvarint(r.b)
	if n <= 0 {
		r.ok = false
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *binReader) svar() int64 {
	if !r.ok {
		return 0
	}
	v, n := binary.Varint(r.b)
	if n <= 0 {
		r.ok = false
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *binReader) intVal() int {
	v := r.svar()
	if int64(int(v)) != v {
		r.ok = false
		return 0
	}
	return int(v)
}

func (r *binReader) boolVal() bool {
	v := r.u8()
	if v > 1 {
		r.ok = false
		return false
	}
	return v == 1
}

func (r *binReader) str() string {
	n := r.uvar()
	if !r.ok || n > uint64(len(r.b)) {
		r.ok = false
		return ""
	}
	if n == 0 {
		return ""
	}
	s := string(r.b[:n])
	r.b = r.b[n:]
	return s
}

// strIn is str as a part of whole, a copy of bytes that end where r's do.
func (r *binReader) strIn(whole string) string {
	n := r.uvar()
	if !r.ok || n > uint64(len(r.b)) {
		r.ok = false
		return ""
	}
	at := len(whole) - len(r.b)
	r.b = r.b[n:]
	return whole[at : at+int(n)]
}

func (r *binReader) bytesOpt() []byte {
	raw := r.uvar()
	if !r.ok || raw == 0 {
		return nil
	}
	n := raw - 1
	if n > uint64(len(r.b)) {
		r.ok = false
		return nil
	}
	out := make([]byte, n)
	copy(out, r.b[:n])
	r.b = r.b[n:]
	return out
}

// sliceLen decodes a nullable slice/map count bounded by remaining input bytes
// (every element occupies at least minElemBytes on the wire).
func (r *binReader) sliceLen(minElemBytes int) (n int, isNil bool) {
	raw := r.uvar()
	if !r.ok || raw == 0 {
		return 0, true
	}
	cnt := raw - 1
	if cnt > uint64(len(r.b)/max(minElemBytes, 1)) {
		r.ok = false
		return 0, true
	}
	return int(cnt), false
}

func (r *binReader) tm() time.Time {
	switch r.u8() {
	case 0:
		return time.Time{}
	case 1:
		sec := int64(r.u64())
		nsec := r.u32()
		if !r.ok || nsec >= 1_000_000_000 {
			r.ok = false
			return time.Time{}
		}
		return time.Unix(sec, int64(nsec)).UTC()
	case 2:
		n := r.uvar()
		if !r.ok || n > uint64(len(r.b)) || n > 64 {
			r.ok = false
			return time.Time{}
		}
		var t time.Time
		if t.UnmarshalBinary(r.b[:n]) != nil {
			r.ok = false
			return time.Time{}
		}
		r.b = r.b[n:]
		return t
	default:
		r.ok = false
		return time.Time{}
	}
}

func (r *binReader) tokens() Tokens {
	return Tokens{
		Input:        r.intVal(),
		Output:       r.intVal(),
		CacheRead:    r.intVal(),
		CacheWrite:   r.intVal(),
		CacheWrite1h: r.intVal(),
	}
}

func (r *binReader) cxUsage() cxUsage {
	return cxUsage{
		Known:      r.u8(),
		Input:      r.intVal(),
		Cached:     r.intVal(),
		CacheWrite: r.intVal(),
		Output:     r.intVal(),
		Reasoning:  r.intVal(),
	}
}

func (r *binReader) cxUsagePtr() *cxUsage {
	if !r.boolVal() {
		return nil
	}
	u := r.cxUsage()
	return &u
}

func (r *binReader) codexContribution() codexContribution {
	flags := r.u8()
	var c codexContribution
	c.ThreadIDConflict = flags&(1<<0) != 0
	c.Compaction = flags&(1<<1) != 0
	c.ResponseID = r.str()
	c.Session = r.str()
	c.ThreadID = r.str()
	c.Turn = r.str()
	c.Model = r.str()
	c.Epoch = r.intVal()
	c.At = r.tm()
	c.Updated = r.tm()
	c.Usage = r.cxUsage()
	if flags&(1<<2) != 0 {
		u := r.cxUsage()
		c.Total = &u
	}
	if flags&(1<<3) != 0 {
		u := r.cxUsage()
		c.CountTotal = &u
	}
	c.CountEpoch = r.intVal()
	if flags&(1<<4) != 0 {
		u := r.cxUsage()
		c.ExpectedCount = &u
	}
	return c
}

func (r *binReader) codexUsageState() codexUsageState {
	var s codexUsageState
	s.Pending = r.intVal()
	if n, isNil := r.sliceLen(12); !isNil {
		s.Entries = make([]codexContribution, n)
		for i := range n {
			s.Entries[i] = r.codexContribution()
			if !r.ok {
				return s
			}
		}
	}
	if n, isNil := r.sliceLen(8); !isNil {
		s.Intervals = make(map[codexInterval][]int, n)
		for range n {
			var k codexInterval
			k.Valid = r.boolVal()
			k.Session = r.str()
			k.Epoch = r.intVal()
			k.TotalInput = r.intVal()
			k.TotalOutput = r.intVal()
			k.Input = r.intVal()
			k.Output = r.intVal()
			var vs []int
			if m, mNil := r.sliceLen(1); !mNil {
				vs = make([]int, m)
				for j := range m {
					vs[j] = r.intVal()
				}
			}
			if !r.ok {
				return s
			}
			s.Intervals[k] = vs
		}
	}
	if n, isNil := r.sliceLen(2); !isNil {
		s.Responses = make(map[string]int, n)
		for range n {
			k := r.str()
			v := r.intVal()
			if !r.ok {
				return s
			}
			s.Responses[k] = v
		}
	}
	s.High = r.cxUsagePtr()
	s.HighAt = r.tm()
	s.Epoch = r.intVal()
	s.Session = r.str()
	s.Turn = r.str()
	if n, isNil := r.sliceLen(2); !isNil {
		s.Models = make(map[string]string, n)
		for range n {
			k := r.str()
			v := r.str()
			if !r.ok {
				return s
			}
			s.Models[k] = v
		}
	}
	s.Conflicts = r.intVal()
	if n, isNil := r.sliceLen(13); !isNil {
		s.Compactions = make(map[string]codexContribution, n)
		for range n {
			k := r.str()
			v := r.codexContribution()
			if !r.ok {
				return s
			}
			s.Compactions[k] = v
		}
	}
	if n, isNil := r.sliceLen(15); !isNil {
		s.CounterBases = make([]codexCounterBase, n)
		for i := range n {
			s.CounterBases[i] = codexCounterBase{
				Confirmed:  r.boolVal(),
				Session:    r.str(),
				Epoch:      r.intVal(),
				At:         r.tm(),
				PreviousAt: r.tm(),
				Base:       r.cxUsage(),
				Start:      r.cxUsage(),
			}
			if !r.ok {
				return s
			}
		}
	}
	s.SnapshotAt = r.tm()
	s.SnapshotThread = r.str()
	s.SnapshotTotal = r.cxUsagePtr()
	s.SnapshotOffset = r.cxUsagePtr()
	if n, isNil := r.sliceLen(13); !isNil {
		s.Copied = make(map[cxCheckpoint]bool, n)
		for range n {
			k := cxCheckpoint{Total: r.cxUsage(), Last: r.cxUsage()}
			v := r.boolVal()
			if !r.ok {
				return s
			}
			s.Copied[k] = v
		}
	}
	if n, isNil := r.sliceLen(2); !isNil {
		s.CopiedTurns = make(map[string]bool, n)
		for range n {
			k := r.str()
			v := r.boolVal()
			if !r.ok {
				return s
			}
			s.CopiedTurns[k] = v
		}
	}
	return s
}

func (r *binReader) claudeUsageVersion() claudeUsageVersion {
	return claudeUsageVersion{
		At:     r.tm(),
		Model:  r.str(),
		Tokens: r.tokens(),
	}
}

func decodeCallFrameBin(data []byte, frame *callFrame) error {
	if !hasBinMagic(data, binMagicCallFrame) {
		return errShardFrame
	}
	r := newBinReader(data[4:])
	prevStrings := frame.Strings
	prevPatches := frame.Patches
	*frame = callFrame{}
	flags := r.u8()
	frame.More = flags&(1<<0) != 0
	st := &frame.State
	st.PiOn = flags&(1<<1) != 0
	st.PiHeader = flags&(1<<2) != 0
	st.PiStepTimes = flags&(1<<3) != 0
	st.GrokOn = flags&(1<<4) != 0
	st.BuddyOn = flags&(1<<5) != 0
	frame.Calls = r.intVal()
	st.ContentHash = r.str()
	st.Size = r.svar()
	st.Mod = r.svar()
	st.Off = r.svar()
	st.Head = r.str()
	st.HeadSize = r.intVal()
	st.Path = r.str()
	st.Agent = r.str()
	st.Parser = r.intVal()
	st.At = r.svar()
	st.End = r.svar()
	st.AsstEnd = r.svar()
	st.Session = r.str()
	st.Requested = r.str()
	st.LastUser = r.tm()
	st.LastAsst = r.tm()
	st.Dsh = r.bytesOpt()
	if r.boolVal() {
		st.PiCwd = r.str()
		st.PiSince = r.tm()
		st.PiProvider = r.str()
		st.PiModel = r.str()
	}
	if r.boolVal() {
		st.GrokSince = r.tm()
		st.GrokModel = r.str()
		st.GrokAsked = r.str()
	}
	if r.boolVal() {
		st.BuddyLast = r.str()
		st.BuddyModelsStamp = r.str()
	}
	if n, isNil := r.sliceLen(1); !isNil {
		if cap(prevStrings) >= n {
			frame.Strings = prevStrings[:n]
		} else {
			frame.Strings = make([]string, n)
		}
		for i := range n {
			frame.Strings[i] = r.str()
		}
	}
	if n, isNil := r.sliceLen(8); !isNil {
		if cap(prevPatches) >= n {
			frame.Patches = prevPatches[:n]
			clear(frame.Patches)
		} else {
			frame.Patches = make([]callPatch, n)
		}
		for i := range n {
			pf := r.u8()
			p := &frame.Patches[i]
			c := &p.Call
			c.Compaction = pf&(1<<0) != 0
			p.Index = r.intVal()
			c.Time = r.tm()
			c.Input = r.intVal()
			c.Output = r.intVal()
			c.CacheRead = r.intVal()
			c.CacheWrite = r.intVal()
			if pf&(1<<4) != 0 {
				c.CacheWrite1h = r.intVal()
				c.Reasoning = r.intVal()
			}
			if pf&(1<<5) != 0 {
				c.TTFT = r.svar()
				c.Millis = r.svar()
				c.Compact = r.svar()
			}
			if pf&(1<<6) != 0 {
				c.From = r.svar()
				c.To = r.svar()
			}
			if pf&(1<<1) != 0 {
				v := math.Float64frombits(r.u64())
				c.Credits = &v
			}
			if pf&(1<<2) != 0 {
				c.ResponseID = r.str()
				c.Agent = r.str()
				c.Session = r.str()
				c.ThreadID = r.str()
				c.Model = r.str()
				c.Requested = r.str()
				c.Effort = r.str()
				c.RequestID = r.str()
				c.Upstream = r.str()
				c.AccountID = r.str()
				c.UserID = r.str()
				c.Error = r.str()
				c.ErrorText = r.str()
				c.Cwd = r.str()
				c.File = r.str()
				c.Msg = r.str()
			}
			tmask := r.u16()
			if tmask&^uint16((1<<13)-1) != 0 {
				return errShardFrame
			}
			for j := range 13 {
				if tmask&(1<<j) != 0 {
					id := r.uvar()
					if id > math.MaxUint32 {
						return errShardFrame
					}
					p.Text[j] = uint32(id)
				}
			}
			if pf&(1<<3) != 0 {
				p.Began = r.tm()
			}
			if !r.ok {
				return errShardFrame
			}
		}
	}
	if !r.ok || len(r.b) != 0 {
		return errShardFrame
	}
	return nil
}

func decodeCallRevisionsBin(data []byte, out *callRevisions) error {
	if !hasBinMagic(data, binMagicCallRevisions) {
		return errShardFrame
	}
	r := newBinReader(data[4:])
	*out = callRevisions{}
	out.Off = r.svar()
	out.ContentHash = r.str()
	out.CompactMs = r.svar()
	out.CXVersion = r.intVal()
	if n, isNil := r.sliceLen(2); !isNil {
		out.Window = make([]claudeWindowEntry, n)
		for i := range n {
			out.Window[i].Key = r.str()
			mf := r.u8()
			if mf == 0 {
				continue
			}
			if mf&1 == 0 {
				return errShardFrame
			}
			m := &claudeContribution{Replied: mf&(1<<2) != 0}
			m.Request = r.str()
			if mf&(1<<1) != 0 {
				u := r.claudeUsageVersion()
				m.Usage = &u
			}
			m.Updated = r.tm()
			if pn, pNil := r.sliceLen(7); !pNil {
				m.Previous = make([]claudeUsageVersion, pn)
				for j := range pn {
					m.Previous[j] = r.claudeUsageVersion()
				}
			}
			m.ReplyDay = r.str()
			if tn, tNil := r.sliceLen(6); !tNil {
				m.Tools = make(claudeTools, 0, tn)
				for range tn {
					tk := r.str()
					tu := claudeToolUsage{
						At:      r.tm(),
						Updated: r.tm(),
						Name:    r.str(),
						Skill:   r.str(),
					}
					if vn, vNil := r.sliceLen(2); !vNil {
						tu.Previous = make([]claudeToolVersion, vn)
						for j := range vn {
							tu.Previous[j] = claudeToolVersion{Name: r.str(), Skill: r.str()}
						}
					}
					if !r.ok {
						return errShardFrame
					}
					m.Tools = append(m.Tools, claudeToolCall{tk, tu})
				}
			}
			m.Call = r.intVal()
			m.Began = r.tm()
			if bn, bNil := r.sliceLen(2); !bNil {
				m.Blocks = make(claudeBlockIDs, 0, bn)
				for range bn {
					bk := r.str()
					bv := r.boolVal()
					if !r.ok {
						return errShardFrame
					}
					if bv {
						m.Blocks = append(m.Blocks, bk)
					}
				}
			}
			if !r.ok {
				return errShardFrame
			}
			out.Window[i].M = m
		}
	}
	cf := r.u8()
	if cf != 0 {
		if cf&1 == 0 {
			return errShardFrame
		}
		cx := &cxRun{
			Meta:      cf&(1<<1) != 0,
			Answering: cf&(1<<2) != 0,
			Session:   r.str(),
			ThreadID:  r.str(),
			Cwd:       r.str(),
			Model:     r.str(),
			Effort:    r.str(),
			Turn:      r.str(),
			Upstream:  r.str(),
			AccountID: r.str(),
			UserID:    r.str(),
		}
		if cf&(1<<3) != 0 {
			u := r.codexUsageState()
			cx.Usage = &u
		}
		if cn, cNil := r.sliceLen(6); !cNil {
			cx.Contexts = make(map[string]cxContext, cn)
			for range cn {
				ck := r.str()
				cv := cxContext{
					Model:    r.str(),
					Effort:   r.str(),
					Cwd:      r.str(),
					Upstream: r.str(),
					LastIn:   r.tm(),
				}
				if !r.ok {
					return errShardFrame
				}
				cx.Contexts[ck] = cv
			}
		}
		if tn, tNil := r.sliceLen(6); !tNil {
			cx.Turns = make(map[string]cxOpen, tn)
			for range tn {
				tk := r.str()
				tv := cxOpen{
					Complete:   r.boolVal(),
					N:          r.intVal(),
					First:      r.intVal(),
					Duration:   r.svar(),
					FirstToken: r.svar(),
				}
				if !r.ok {
					return errShardFrame
				}
				cx.Turns[tk] = tv
			}
		}
		cx.LastIn = r.tm()
		cx.LastCall = r.tm()
		cx.AskedAt = r.tm()
		cx.Answered = r.tm()
		cx.AskedTurn = r.str()
		cx.LastEnd = r.svar()
		if mn, mNil := r.sliceLen(3); !mNil {
			cx.Timings = make([]cxCallTiming, mn)
			for j := range mn {
				cx.Timings[j] = cxCallTiming{
					Input:    r.tm(),
					Previous: r.intVal(),
					End:      r.tm(),
				}
			}
		}
		cx.LastIndex = r.intVal()
		out.CX = cx
	}
	if !r.ok || len(r.b) != 0 {
		return errShardFrame
	}
	return nil
}

func decodeCodexWindowHeadBin(headBytes []byte) (codexWindowHead, bool) {
	r := newBinReader(headBytes)
	h := codexWindowHead{
		Version:     r.intVal(),
		Parser:      r.intVal(),
		Size:        r.svar(),
		Off:         r.svar(),
		ContentHash: r.str(),
	}
	return h, r.ok && len(r.b) == 0
}

func decodeCodexUsageStateBin(body []byte) (codexUsageState, bool) {
	r := newBinReader(body)
	s := r.codexUsageState()
	return s, r.ok && len(r.b) == 0
}

func decodePackIndexBin(data []byte) ([]packEntry, bool) {
	if !hasBinMagic(data, binMagicPackIndex) {
		return nil, false
	}
	r := newBinReader(data[4:])
	n, isNil := r.sliceLen(3)
	if !r.ok {
		return nil, false
	}
	if isNil {
		return nil, len(r.b) == 0
	}
	es := make([]packEntry, n)
	// The entries are kept for as long as the pack is (packsFor), thousands
	// of them: their paths are parts of one copy of the index, which is
	// little else, and not a string each among what else was being read.
	whole := string(r.b)
	for i := range n {
		es[i] = packEntry{
			Path: r.strIn(whole),
			Off:  r.svar(),
			N:    r.svar(),
		}
		if !r.ok {
			return nil, false
		}
	}
	return es, r.ok && len(r.b) == 0
}
