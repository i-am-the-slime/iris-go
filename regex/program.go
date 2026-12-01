package regex

import (
	"regexp"
	"regexp/syntax"
	"slices"
	"sync"
	"unicode/utf8"
)

// A program is an RE2 pattern run by a backtracker of its own, which finds
// what package regexp finds: the same leftmost-first match, in the same
// instructions, explored in the same order, each instruction tried at each
// position at most once. regexp's own backtracker clears a bit for every
// instruction at every position of the string before each search, so that
// matching a token at the start of a long string costs as much as the whole
// string; this one clears only the bits a search set. It also reads ASCII
// without decoding it, tests an ASCII character against a precomputed set,
// and skips the positions where no match can start.
//
// A pattern holding an instruction it does not know, or a string too long
// for its bits, is left to regexp.
type program struct {
	fallback     *regexp.Regexp
	instructions []instruction
	start        uint32
	condition    syntax.EmptyOp
	numberOfCaps int
	// starts holds the ASCII characters a match can start with, and
	// startsAboveASCII whether one can start with anything else; a match that
	// may be empty or start with an assertion starts anywhere.
	starts           asciiSet
	startsAnywhere   bool
	startsAboveASCII bool
	states           sync.Pool
	// forward finds where a match ends, and backward, for a pattern that is not
	// anchored, where it starts; wholeGroup is whether the pattern's one group
	// spans the whole match, which then needs no backtracking at all.
	forward    *dfa
	backward   *dfa
	wholeGroup bool
	// choices, for a one-pass pattern, tell its groups without backtracking.
	choices []choice
}

type instruction struct {
	op    syntax.InstOp
	out   uint32
	arg   uint32
	ascii asciiSet
	inst  *syntax.Inst
}

type asciiSet [2]uint64

func (set *asciiSet) add(c rune) {
	set[c/64] |= 1 << (c % 64)
}

func (set *asciiSet) has(c byte) bool {
	return set[c/64]&(1<<(c%64)) != 0
}

// maxVisitedBits bounds the bits of a search, one per instruction and
// position, beyond which regexp's linear-time machine runs it instead.
const maxVisitedBits = 1 << 23

func newProgram(fallback *regexp.Regexp, expression string) *program {
	parsed, err := syntax.Parse(expression, syntax.Perl)
	if err != nil {
		return nil
	}
	simplified := parsed.Simplify()
	compiled, err := syntax.Compile(simplified)
	if err != nil {
		return nil
	}
	p := &program{
		fallback:     fallback,
		instructions: make([]instruction, len(compiled.Inst)),
		start:        uint32(compiled.Start),
		condition:    compiled.StartCond(),
		numberOfCaps: compiled.NumCap,
	}
	for pc := range compiled.Inst {
		inst := &compiled.Inst[pc]
		switch inst.Op {
		case syntax.InstAlt, syntax.InstCapture, syntax.InstEmptyWidth, syntax.InstNop,
			syntax.InstMatch, syntax.InstFail, syntax.InstRune, syntax.InstRune1,
			syntax.InstRuneAny, syntax.InstRuneAnyNotNL:
		default:
			return nil
		}
		translated := instruction{op: inst.Op, out: inst.Out, arg: inst.Arg, inst: inst}
		if inst.Op == syntax.InstRune {
			for c := rune(0); c < utf8.RuneSelf; c++ {
				if inst.MatchRune(c) {
					translated.ascii.add(c)
				}
			}
		}
		p.instructions[pc] = translated
	}
	p.findStarts()
	p.addDFAs(simplified, compiled)
	return p
}

// findStarts follows the instructions from the start through those that
// consume nothing to the first that read a character.
func (p *program) findStarts() {
	seen := make([]bool, len(p.instructions))
	pending := []uint32{p.start}
	for len(pending) > 0 {
		pc := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[pc] {
			continue
		}
		seen[pc] = true
		inst := &p.instructions[pc]
		switch inst.op {
		case syntax.InstAlt:
			pending = append(pending, inst.out, inst.arg)
		case syntax.InstCapture, syntax.InstNop:
			pending = append(pending, inst.out)
		case syntax.InstRune:
			p.starts[0] |= inst.ascii[0]
			p.starts[1] |= inst.ascii[1]
			p.startsAboveASCII = p.startsAboveASCII || matchesAboveASCII(inst.inst)
		case syntax.InstRune1:
			if r := inst.inst.Rune[0]; r < utf8.RuneSelf {
				p.starts.add(r)
			} else {
				p.startsAboveASCII = true
			}
		case syntax.InstFail:
		default:
			p.startsAnywhere = true
			return
		}
	}
}

// matchesAboveASCII is false only where the instruction's ranges end before
// U+0080 and it ignores no case, under which K matches the Kelvin sign.
func matchesAboveASCII(inst *syntax.Inst) bool {
	if syntax.Flags(inst.Arg)&syntax.FoldCase != 0 || len(inst.Rune) == 0 {
		return true
	}
	return inst.Rune[len(inst.Rune)-1] >= utf8.RuneSelf
}

func (p *program) MatchString(s string) bool {
	if !p.fits(s) {
		return p.fallback.MatchString(s)
	}
	return p.search(s, 0, 0, nil) != nil
}

func (p *program) FindStringSubmatchIndex(s string) []int {
	if !p.fits(s) {
		return p.fallback.FindStringSubmatchIndex(s)
	}
	return p.search(s, 0, p.numberOfCaps, nil)
}

// findSubmatchInto is FindStringSubmatchIndex appending to into, which a
// caller that reads the match and lets it go can keep on its stack.
func (p *program) findSubmatchInto(s string, into []int) []int {
	if !p.fits(s) {
		return p.fallback.FindStringSubmatchIndex(s)
	}
	if found := p.search(s, 0, p.numberOfCaps, into); len(found) > 0 {
		return found
	}
	return nil
}

func (p *program) FindAllStringIndex(s string, n int) [][]int {
	if !p.fits(s) {
		return p.fallback.FindAllStringIndex(s, n)
	}
	return p.all(s, n, 2)
}

func (p *program) FindAllStringSubmatchIndex(s string, n int) [][]int {
	if !p.fits(s) {
		return p.fallback.FindAllStringSubmatchIndex(s, n)
	}
	return p.all(s, n, p.numberOfCaps)
}

func (p *program) NumSubexp() int              { return p.fallback.NumSubexp() }
func (p *program) SubexpNames() []string       { return p.fallback.SubexpNames() }
func (p *program) SubexpIndex(name string) int { return p.fallback.SubexpIndex(name) }

func (p *program) fits(s string) bool {
	return (len(s)+1)*len(p.instructions) <= maxVisitedBits
}

// all is regexp's loop over successive matches: an empty match right after
// the previous match is dropped, and the search moves on a character past
// every empty match. The matches share one backing array.
func (p *program) all(s string, n int, caps int) [][]int {
	if n == 0 {
		return nil
	}
	var flat []int
	var ends []int
	for pos, previousEnd := 0, -1; pos <= len(s); {
		before := len(flat)
		flat = p.search(s, pos, caps, flat)
		if len(flat) == before {
			break
		}
		match := flat[before:]
		accept := true
		if match[1] == pos {
			if match[0] == previousEnd {
				accept = false
			}
			if _, width := step(s, pos); width > 0 {
				pos += width
			} else {
				pos = len(s) + 1
			}
		} else {
			pos = match[1]
		}
		previousEnd = match[1]
		if !accept {
			flat = flat[:before]
			continue
		}
		ends = append(ends, len(flat))
		if len(ends) == n {
			break
		}
	}
	if len(ends) == 0 {
		return nil
	}
	matches := make([][]int, len(ends))
	start := 0
	for index, end := range ends {
		matches[index] = flat[start:end:end]
		start = end
	}
	return matches
}

type job struct {
	pc  uint32
	arg bool
	pos int
}

type state struct {
	jobs     []job
	visited  []uint64
	lowest   int
	highest  int
	stride   int
	caps     []int
	matchCap []int
}

// search appends to found the leftmost match at or after pos, its whole
// span and the spans of its groups, padded with -1 to every group of the
// pattern, or appends nothing.
func (p *program) search(s string, pos int, caps int, found []int) []int {
	if p.condition == ^syntax.EmptyOp(0) {
		return found
	}
	anchored := p.condition&syntax.EmptyBeginText != 0
	if anchored && pos != 0 {
		return found
	}
	if p.forward != nil {
		if searched, decided := p.searchByDFA(s, pos, caps, found); decided {
			return searched
		}
	}
	st := p.state(len(s), caps)
	defer p.release(st)
	matched := false
	if anchored {
		if len(st.caps) > 0 {
			st.caps[0] = pos
		}
		matched = p.backtrack(st, s, pos)
	} else {
		for pos <= len(s) {
			pos = p.nextStart(s, pos)
			if len(st.caps) > 0 {
				st.caps[0] = pos
			}
			if p.backtrack(st, s, pos) {
				matched = true
				break
			}
			_, width := step(s, pos)
			if width == 0 {
				break
			}
			pos += width
		}
	}
	if !matched {
		return found
	}
	if caps == 0 {
		return append(found, 0)
	}
	found = append(found, st.matchCap...)
	for range p.padded(caps) - len(st.matchCap) {
		found = append(found, -1)
	}
	return found
}

// padded is the length of a match found with caps positions: a whole
// submatch has one pair for every group of the pattern, as regexp pads it.
func (p *program) padded(caps int) int {
	if caps < p.numberOfCaps {
		return caps
	}
	return (1 + p.fallback.NumSubexp()) * 2
}

// nextStart is the first position from pos where a match may start: an
// ASCII character it can start with, a character beyond ASCII when one can
// start with that, or the end of the string.
func (p *program) nextStart(s string, pos int) int {
	if p.startsAnywhere {
		return pos
	}
	for pos < len(s) {
		c := s[pos]
		if c < utf8.RuneSelf {
			if p.starts.has(c) {
				return pos
			}
		} else if p.startsAboveASCII {
			return pos
		}
		pos++
	}
	return pos
}

func (p *program) state(length int, caps int) *state {
	st, _ := p.states.Get().(*state)
	if st == nil {
		st = &state{}
	}
	st.stride = len(p.instructions)
	words := ((length+1)*st.stride + 63) / 64
	if len(st.visited) < words {
		st.visited = make([]uint64, words)
	}
	st.lowest, st.highest = len(st.visited), -1
	st.jobs = st.jobs[:0]
	st.caps = resetCaps(st.caps, caps)
	st.matchCap = resetCaps(st.matchCap, caps)
	return st
}

func resetCaps(caps []int, length int) []int {
	if cap(caps) < length {
		caps = make([]int, length)
	}
	caps = caps[:length]
	for index := range caps {
		caps[index] = -1
	}
	return caps
}

func (p *program) release(st *state) {
	if st.highest >= st.lowest {
		clear(st.visited[st.lowest : st.highest+1])
	}
	p.states.Put(st)
}

func (st *state) shouldVisit(pc uint32, pos int) bool {
	bit := pos*st.stride + int(pc)
	word := bit / 64
	mask := uint64(1) << (bit % 64)
	if st.visited[word]&mask != 0 {
		return false
	}
	st.visited[word] |= mask
	st.lowest = min(st.lowest, word)
	st.highest = max(st.highest, word)
	return true
}

func (p *program) push(st *state, pc uint32, pos int, arg bool) {
	if p.instructions[pc].op != syntax.InstFail && (arg || st.shouldVisit(pc, pos)) {
		st.jobs = append(st.jobs, job{pc: pc, arg: arg, pos: pos})
	}
}

// backtrack is regexp's tryBacktrack for a leftmost-first match.
func (p *program) backtrack(st *state, s string, startPos int) bool {
	p.push(st, p.start, startPos, false)
	for len(st.jobs) > 0 {
		last := len(st.jobs) - 1
		pc, pos, arg := st.jobs[last].pc, st.jobs[last].pos, st.jobs[last].arg
		st.jobs = st.jobs[:last]
		goto skip
	checkAndLoop:
		if !st.shouldVisit(pc, pos) {
			continue
		}
	skip:
		inst := &p.instructions[pc]
		switch inst.op {
		case syntax.InstAlt:
			if arg {
				arg = false
				pc = inst.arg
				goto checkAndLoop
			}
			p.push(st, pc, pos, true)
			pc = inst.out
			goto checkAndLoop
		case syntax.InstRune:
			if pos < len(s) && s[pos] < utf8.RuneSelf {
				if !inst.ascii.has(s[pos]) {
					continue
				}
				pos++
			} else {
				r, width := step(s, pos)
				if r == endOfText || !inst.inst.MatchRune(r) {
					continue
				}
				pos += width
			}
			pc = inst.out
			goto checkAndLoop
		case syntax.InstRune1:
			r, width := step(s, pos)
			if r != inst.inst.Rune[0] {
				continue
			}
			pos += width
			pc = inst.out
			goto checkAndLoop
		case syntax.InstRuneAnyNotNL:
			r, width := step(s, pos)
			if r == '\n' || r == endOfText {
				continue
			}
			pos += width
			pc = inst.out
			goto checkAndLoop
		case syntax.InstRuneAny:
			r, width := step(s, pos)
			if r == endOfText {
				continue
			}
			pos += width
			pc = inst.out
			goto checkAndLoop
		case syntax.InstCapture:
			if arg {
				st.caps[inst.arg] = pos
				continue
			}
			if inst.arg < uint32(len(st.caps)) {
				p.push(st, pc, st.caps[inst.arg], true)
				st.caps[inst.arg] = pos
			}
			pc = inst.out
			goto checkAndLoop
		case syntax.InstEmptyWidth:
			if syntax.EmptyOp(inst.arg)&^context(s, pos) != 0 {
				continue
			}
			pc = inst.out
			goto checkAndLoop
		case syntax.InstNop:
			pc = inst.out
			goto checkAndLoop
		case syntax.InstMatch:
			if len(st.caps) == 0 {
				return true
			}
			if len(st.caps) > 1 {
				st.caps[1] = pos
			}
			if st.matchCap[1] == -1 {
				copy(st.matchCap, st.caps)
			}
			return true
		}
	}
	return false
}

const endOfText rune = -1

func step(s string, pos int) (rune, int) {
	if pos >= len(s) {
		return endOfText, 0
	}
	if c := s[pos]; c < utf8.RuneSelf {
		return rune(c), 1
	}
	return utf8.DecodeRuneInString(s[pos:])
}

func context(s string, pos int) syntax.EmptyOp {
	before, after := endOfText, endOfText
	if uint(pos-1) < uint(len(s)) {
		before, _ = utf8.DecodeLastRuneInString(s[:pos])
	}
	if uint(pos) < uint(len(s)) {
		after, _ = utf8.DecodeRuneInString(s[pos:])
	}
	return syntax.EmptyOpContext(before, after)
}

// addDFAs builds the dfas of the pattern: a forward one, and for a pattern
// that is not anchored a backward one, without which neither runs.
func (p *program) addDFAs(simplified *syntax.Regexp, compiled *syntax.Prog) {
	anchored := p.condition&syntax.EmptyBeginText != 0
	forward := newDFA(compiled, dfaMode{unanchored: !anchored})
	if forward == nil {
		return
	}
	if !anchored {
		reversedPattern := reversed(simplified)
		if reversedPattern == nil {
			return
		}
		reversedProgram, err := syntax.Compile(reversedPattern)
		if err != nil {
			return
		}
		p.backward = newDFA(reversedProgram, dfaMode{longest: true})
		if p.backward == nil {
			return
		}
	}
	p.forward = forward
	p.wholeGroup = wholeGroup(simplified) && p.fallback.NumSubexp() == 1
	p.findChoices()
}

// searchByDFA is search for ASCII text, which the dfas read a table lookup a
// character: the forward one finds where the match ends, the backward one
// where it starts, and the backtracker, run between the two, its groups. It
// reports false where a dfa met a character beyond ASCII.
func (p *program) searchByDFA(s string, pos int, caps int, found []int) ([]int, bool) {
	end, matched, decided := p.forward.end(s, pos)
	if !decided {
		return found, false
	}
	if !matched {
		return found, true
	}
	start := pos
	if p.backward != nil {
		if start, decided = p.backward.start(s, pos, end); !decided {
			return found, false
		}
	}
	found = slices.Grow(found, p.padded(caps))
	switch {
	case caps == 0:
		return append(found, 0), true
	case caps == 2 || p.wholeGroup:
		found = append(found, start, end)
		if caps > 2 {
			found = append(found, start, end)
		}
		for range p.padded(caps) - min(caps, 4) {
			found = append(found, -1)
		}
		return found, true
	}
	if p.choices != nil {
		before := len(found)
		for range p.padded(caps) {
			found = append(found, -1)
		}
		if p.walkGroups(s, start, end, found[before:before+caps]) {
			return found, true
		}
		found = found[:before]
	}
	st := p.state(end, caps)
	defer p.release(st)
	st.caps[0] = start
	if !p.backtrack(st, s[:end], start) {
		return found, false
	}
	found = append(found, st.matchCap...)
	for range p.padded(caps) - len(st.matchCap) {
		found = append(found, -1)
	}
	return found, true
}
