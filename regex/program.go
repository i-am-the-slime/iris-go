package regex

import (
	"math"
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
// A pattern holding an instruction it does not know is left to regexp, and so
// is a search of a long string where one try of the backtracker reaches
// further than the positions its bits can mark at once.
type program struct {
	fallback     *regexp.Regexp
	instructions []instruction
	start        uint32
	condition    syntax.EmptyOp
	numberOfCaps int
	// starts holds the ASCII characters a match can start with, and
	// startsAboveASCII whether one can start with anything else; a match that
	// may be empty starts anywhere.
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
	// caseWords is whether `\b` and `\B` take the long s and the Kelvin sign
	// for word characters (newProgramWithWords).
	caseWords bool
	// looksAhead is whether an assertion looks at the character after a
	// position, which a match's end then needs too.
	looksAhead bool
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
// position: a longer string is searched a window of positions at a time, and
// a try that reaches past its window by regexp's linear-time machine. A
// variable, so that tests can make the window small.
var maxVisitedBits = 1 << 23

func newProgram(fallback *regexp.Regexp, expression string) *program {
	return newProgramWithWords(fallback, expression, false)
}

// newProgramWithWords is newProgram for a pattern whose word characters, for
// `\b` and `\B`, include the long s and the Kelvin sign, as they do in
// JavaScript under the u and i flags. regexp knows only ASCII ones, so such a
// program never leaves a search to it (window, matchAt).
func newProgramWithWords(fallback *regexp.Regexp, expression string, caseWords bool) *program {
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
	for _, inst := range compiled.Inst {
		boundaries := syntax.EmptyWordBoundary | syntax.EmptyNoWordBoundary
		p.caseWords = p.caseWords || caseWords && inst.Op == syntax.InstEmptyWidth && syntax.EmptyOp(inst.Arg)&boundaries != 0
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
// consume nothing, assertions too, to the first that read a character.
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
		case syntax.InstCapture, syntax.InstNop, syntax.InstEmptyWidth:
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
	found, decided := p.search(s, 0, 0, nil)
	if !decided {
		return p.fallback.MatchString(s)
	}
	return found != nil
}

func (p *program) FindStringSubmatchIndex(s string) []int {
	found, decided := p.search(s, 0, p.numberOfCaps, nil)
	if !decided {
		return p.fallback.FindStringSubmatchIndex(s)
	}
	return found
}

// findSubmatchInto is FindStringSubmatchIndex appending to into, which a
// caller that reads the match and lets it go can keep on its stack.
func (p *program) findSubmatchInto(s string, into []int) []int {
	found, decided := p.search(s, 0, p.numberOfCaps, into)
	if !decided {
		return p.fallback.FindStringSubmatchIndex(s)
	}
	if len(found) > 0 {
		return found
	}
	return nil
}

func (p *program) FindAllStringIndex(s string, n int) [][]int {
	if matches, decided := p.all(s, n, 2); decided {
		return matches
	}
	return p.fallback.FindAllStringIndex(s, n)
}

func (p *program) FindAllStringSubmatchIndex(s string, n int) [][]int {
	if matches, decided := p.all(s, n, p.numberOfCaps); decided {
		return matches
	}
	return p.fallback.FindAllStringSubmatchIndex(s, n)
}

func (p *program) NumSubexp() int              { return p.fallback.NumSubexp() }
func (p *program) SubexpNames() []string       { return p.fallback.SubexpNames() }
func (p *program) SubexpIndex(name string) int { return p.fallback.SubexpIndex(name) }

// window is how many positions the backtracker's bits mark at once: a string
// that has more is searched with the window moved along it (search). A
// program with caseWords marks the whole string at once.
func (p *program) window() int {
	if p.caseWords {
		return math.MaxInt / 2
	}
	return max(1, maxVisitedBits/len(p.instructions)-1)
}

// all is regexp's loop over successive matches: an empty match right after
// the previous match is dropped, and the search moves on a character past
// every empty match. The matches share one backing array. It reports false
// where a search of a long string was left undecided.
func (p *program) all(s string, n int, caps int) ([][]int, bool) {
	if n == 0 {
		return nil, true
	}
	var flat []int
	var ends []int
	for pos, previousEnd := 0, -1; pos <= len(s); {
		before := len(flat)
		var decided bool
		if flat, decided = p.search(s, pos, caps, flat); !decided {
			return nil, false
		}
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
		return nil, true
	}
	matches := make([][]int, len(ends))
	start := 0
	for index, end := range ends {
		matches[index] = flat[start:end:end]
		start = end
	}
	return matches, true
}

type job struct {
	pc  uint32
	arg bool
	pos int
}

type state struct {
	jobs    []job
	visited []uint64
	// The bits mark the positions from base to limit, a window that a search
	// of a long string moves along it. A search between a dfa's start and end
	// marks only the positions of its match.
	base  int
	limit int
	// overflow is whether a backtrack reached past the window, which leaves
	// the search undecided.
	overflow bool
	lowest   int
	highest  int
	stride   int
	caps     []int
	matchCap []int
}

// search appends to found the leftmost match at or after pos, its whole
// span and the spans of its groups, padded with -1 to every group of the
// pattern, or appends nothing. It reports false, undecided, where one try of
// the backtracker reached further than its window of positions, which only a
// string longer than the window can make it do.
//
// The bits mark the positions of a window that starts where the search does,
// and the window moves on to the next start once that is half way through it.
// The bits only spare the backtracker trying an instruction at a position
// again, which fails again wherever it was first tried from, so forgetting
// the bits of the positions behind changes no match.
func (p *program) search(s string, pos int, caps int, found []int) ([]int, bool) {
	if p.condition == ^syntax.EmptyOp(0) {
		return found, true
	}
	anchored := p.condition&syntax.EmptyBeginText != 0
	if anchored && pos != 0 {
		return found, true
	}
	if p.forward != nil {
		if searched, decided := p.searchByDFA(s, pos, caps, found); decided {
			return searched, true
		}
	}
	window := p.window()
	st := p.state(pos, min(len(s), pos+window-1), caps)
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
			if pos-st.base > window/2 {
				st.move(pos, min(len(s), pos+window-1))
			}
			if len(st.caps) > 0 {
				st.caps[0] = pos
			}
			if p.backtrack(st, s, pos) {
				matched = true
				break
			}
			if st.overflow {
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
		return found, !st.overflow
	}
	if caps == 0 {
		return append(found, 0), true
	}
	found = append(found, st.matchCap...)
	for range p.padded(caps) - len(st.matchCap) {
		found = append(found, -1)
	}
	return found, true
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

func (p *program) state(base int, limit int, caps int) *state {
	st, _ := p.states.Get().(*state)
	if st == nil {
		st = &state{}
	}
	st.stride = len(p.instructions)
	st.base, st.limit, st.overflow = base, limit, false
	words := ((limit-base+1)*st.stride + 63) / 64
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

// move clears the bits the searches so far set and moves the window to the
// positions from base to limit.
func (st *state) move(base int, limit int) {
	if st.highest >= st.lowest {
		clear(st.visited[st.lowest : st.highest+1])
	}
	st.lowest, st.highest = len(st.visited), -1
	st.base, st.limit = base, limit
}

func (p *program) release(st *state) {
	if st.highest >= st.lowest {
		clear(st.visited[st.lowest : st.highest+1])
	}
	p.states.Put(st)
}

func (st *state) shouldVisit(pc uint32, pos int) bool {
	if pos > st.limit {
		st.overflow = true
		return false
	}
	bit := (pos-st.base)*st.stride + int(pc)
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
		if st.overflow {
			return false
		}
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
			if syntax.EmptyOp(inst.arg)&^p.context(s, pos) != 0 {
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

// context is the context of the assertions at pos: syntax.EmptyOpContext of the
// characters around it, with the program's word characters.
func (p *program) context(s string, pos int) syntax.EmptyOp {
	if !p.caseWords {
		return context(s, pos)
	}
	before, after := endOfText, endOfText
	if pos > 0 {
		before, _ = utf8.DecodeLastRuneInString(s[:pos])
	}
	if pos < len(s) {
		after, _ = utf8.DecodeRuneInString(s[pos:])
	}
	context := syntax.EmptyOpContext(before, after) &^ (syntax.EmptyWordBoundary | syntax.EmptyNoWordBoundary)
	if isCaseWord(before) != isCaseWord(after) {
		return context | syntax.EmptyWordBoundary
	}
	return context | syntax.EmptyNoWordBoundary
}

// isCaseWord is whether r is a word character of JavaScript's under the u
// and i flags: an ASCII one, the long s or the Kelvin sign, which fold to s
// and k.
func isCaseWord(r rune) bool {
	return syntax.IsWordChar(r) || r == '\u017f' || r == '\u212a'
}

func context(s string, pos int) syntax.EmptyOp {
	before, after := endOfASCII, endOfASCII
	if uint(pos-1) < uint(len(s)) {
		if before = int(s[pos-1]); before >= utf8.RuneSelf {
			return decodedContext(s, pos)
		}
	}
	if uint(pos) < uint(len(s)) {
		if after = int(s[pos]); after >= utf8.RuneSelf {
			return decodedContext(s, pos)
		}
	}
	return asciiContexts[before][after]
}

// endOfASCII stands for the end of the text in asciiContexts: the index after
// the ASCII characters, which a byte of the text never stands for, as context
// decodes a byte beyond ASCII instead.
const endOfASCII = utf8.RuneSelf

// asciiContexts is the context between two ASCII characters, or an ASCII
// character and an end of the text, which the backtracker asks for at every
// position a `\b` or `^` is tried at, without decoding either.
var asciiContexts = func() (contexts [utf8.RuneSelf + 1][utf8.RuneSelf + 1]syntax.EmptyOp) {
	asRune := func(c int) rune {
		if c == endOfASCII {
			return endOfText
		}
		return rune(c)
	}
	for before := range utf8.RuneSelf + 1 {
		for after := range utf8.RuneSelf + 1 {
			contexts[before][after] = syntax.EmptyOpContext(asRune(before), asRune(after))
		}
	}
	return contexts
}()

func decodedContext(s string, pos int) syntax.EmptyOp {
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
	forward := newDFA(compiled, dfaMode{unanchored: !anchored, caseWords: p.caseWords})
	if forward == nil {
		return
	}
	if !anchored {
		reversedProgram, err := syntax.Compile(reversed(simplified))
		if err != nil {
			return
		}
		p.backward = newDFA(reversedProgram, dfaMode{longest: true, caseWords: p.caseWords})
		if p.backward == nil {
			return
		}
	}
	p.forward = forward
	p.wholeGroup = wholeGroup(simplified) && p.fallback.NumSubexp() == 1
	for _, inst := range compiled.Inst {
		lookingAhead := syntax.EmptyEndText | syntax.EmptyEndLine | syntax.EmptyWordBoundary | syntax.EmptyNoWordBoundary
		p.looksAhead = p.looksAhead || inst.Op == syntax.InstEmptyWidth && syntax.EmptyOp(inst.Arg)&lookingAhead != 0
	}
	p.findChoices()
}

// searchByDFA is search by the dfas, which read a table lookup a character:
// the forward one finds where the match ends, the backward one where it
// starts, and the backtracker, run between the two, its groups. It reports
// false where the backward dfa met a byte that is not UTF-8, or the groups
// need more positions than the backtracker's window.
func (p *program) searchByDFA(s string, pos int, caps int, found []int) ([]int, bool) {
	if p.backward != nil {
		pos = p.nextStart(s, pos)
	}
	end, matched := p.forward.end(s, pos)
	if !matched {
		return found, true
	}
	if caps == 0 {
		return append(found, 0), true
	}
	start := pos
	if p.backward != nil {
		var decided bool
		if start, decided = p.backward.start(s, pos, end); !decided {
			return found, false
		}
	}
	found = slices.Grow(found, p.padded(caps))
	switch {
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
	if end-start+1 > p.window() {
		return found, false
	}
	// The match ends at end, so the backtracker need not read further,
	// unless an assertion looks at what follows a position.
	searched, limit := s[:end], end
	if p.looksAhead {
		searched, limit = s, min(len(s), start+p.window()-1)
	}
	st := p.state(start, limit, caps)
	defer p.release(st)
	st.caps[0] = start
	if !p.backtrack(st, searched, start) {
		return found, false
	}
	found = append(found, st.matchCap...)
	for range p.padded(caps) - len(st.matchCap) {
		found = append(found, -1)
	}
	return found, true
}

// matchAt is the match that starts exactly at byte offset at, seen in the
// context of the character before it, as exec.go's matchAt finds it with
// regexp, for a program with caseWords, which regexp cannot run.
func (p *program) matchAt(s string, at int) []int {
	if p.condition == ^syntax.EmptyOp(0) || p.condition&syntax.EmptyBeginText != 0 && at != 0 {
		return nil
	}
	st := p.state(at, min(len(s), at+p.window()-1), p.numberOfCaps)
	defer p.release(st)
	if len(st.caps) > 0 {
		st.caps[0] = at
	}
	if !p.backtrack(st, s, at) {
		return nil
	}
	match := slices.Clone(st.matchCap)
	for range p.padded(p.numberOfCaps) - len(match) {
		match = append(match, -1)
	}
	return match
}
