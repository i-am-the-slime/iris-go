package regex

import (
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A dfa finds where a match ends, or, run backwards, where it starts, a
// table lookup per character. It is built whole when the pattern is
// compiled, from the sets of instructions the backtracker could be at after
// each character, in the backtracker's order of preference: the states.
// Where a state's instructions reach a match, the ones it prefers less are
// dropped, so the last position a forward run passes a match at is where the
// backtracker's match would end (RE2's leftmost-first DFA). A run that is not
// anchored starts the pattern afresh at each character until it has seen a
// match.
//
// An assertion looks at the characters on both sides of a position, so a
// state keeps the instructions up to its assertions, with what it needs to
// know of the character before (the start of the text, a newline, a word
// character), and a transition, which knows the character after, decides
// them, and with them whether a match ends before that character (RE2's and
// Rust's lazy DFAs do the same). The end of the text is one more class of
// character, read once at the end of a run.
//
// A pattern with more states than maxStates, or more classes of characters
// than a byte tells apart, has no dfa. A run gives up only on a byte that is
// not UTF-8 where it reads backwards, leaving the search to the backtracker.
type dfa struct {
	classes [utf8.RuneSelf]uint8
	// aboveASCII starts the runs of characters beyond ASCII that every
	// instruction treats alike, of the classes in aboveClasses.
	aboveASCII   []rune
	aboveClasses []uint8
	endOfText    uint8
	numClasses   int
	// next is the state after each state and class of character, and
	// matching whether a match ended before the character that led to it.
	next     []int32
	matching []bool
	// starts is the state a run begins in after each kind of character.
	starts [numberOfKinds]int32
	// caseWords takes the long s and the Kelvin sign for word characters.
	caseWords bool
}

const (
	maxStates = 2000
	dead      = int32(0)
)

// The kinds of character an assertion tells apart in the character before a
// position, the start of the text standing for the one before the first.
const (
	kindStartOfText = iota
	kindNewline
	kindWord
	kindOther
	numberOfKinds
)

// wordBefore marks, in a state's context, that the character before is a
// word character; the other bits are syntax's.
const wordBefore = syntax.EmptyWordBoundary

func kindBits(kind int) syntax.EmptyOp {
	switch kind {
	case kindStartOfText:
		return syntax.EmptyBeginText | syntax.EmptyBeginLine
	case kindNewline:
		return syntax.EmptyBeginLine
	case kindWord:
		return wordBefore
	}
	return 0
}

func kindOf(r rune, caseWords bool) int {
	switch {
	case r == endOfText:
		return kindStartOfText
	case r == '\n':
		return kindNewline
	case syntax.IsWordChar(r), caseWords && isCaseWord(r):
		return kindWord
	}
	return kindOther
}

// asciiKinds is kindOf for ASCII characters, and the start of the text at
// endOfASCII.
var asciiKinds = func() (kinds [utf8.RuneSelf + 1]uint8) {
	for c := range utf8.RuneSelf {
		kinds[c] = uint8(kindOf(rune(c), false))
	}
	kinds[endOfASCII] = kindStartOfText
	return kinds
}()

// contextBetween is syntax.EmptyOpContext for a character before of which the
// state knows the bits before, and the character after, endOfText included.
func contextBetween(before syntax.EmptyOp, after rune, caseWords bool) syntax.EmptyOp {
	context := before & (syntax.EmptyBeginText | syntax.EmptyBeginLine)
	if after == endOfText {
		context |= syntax.EmptyEndText | syntax.EmptyEndLine
	} else if after == '\n' {
		context |= syntax.EmptyEndLine
	}
	if (before&wordBefore != 0) != (syntax.IsWordChar(after) || caseWords && isCaseWord(after)) {
		context |= syntax.EmptyWordBoundary
	} else {
		context |= syntax.EmptyNoWordBoundary
	}
	return context
}

type dfaMode struct {
	// longest keeps every instruction after a match, for the longest one.
	longest bool
	// unanchored starts the pattern again at every character.
	unanchored bool
	// caseWords takes the long s and the Kelvin sign for word characters.
	caseWords bool
}

type dfaState struct {
	// pending are the instructions the state is at, in order of preference
	// (gather), and before what their assertions need to know of the
	// character before.
	pending []uint32
	before  syntax.EmptyOp
	// matching is whether a match ended before the character just read, and
	// matched whether the run has seen a match, after which it starts nothing
	// new.
	matching bool
	matched  bool
}

func (state dfaState) key() string {
	var key strings.Builder
	for _, pc := range state.pending {
		key.WriteRune(rune(pc) + 1)
	}
	// No instruction writes a 0, which ends them.
	key.WriteByte(0)
	key.WriteByte(byte(state.before))
	if state.matching {
		key.WriteByte('m')
	}
	if state.matched {
		key.WriteByte('M')
	}
	return key.String()
}

type dfaBuilder struct {
	program *syntax.Prog
	mode    dfaMode
	built   *dfa
	states  []dfaState
	ids     map[string]int32
	// samples holds a character of each class, endOfText for its own.
	samples []rune
}

// newDFA builds the dfa of a program, or nil where it cannot.
func newDFA(program *syntax.Prog, mode dfaMode) *dfa {
	if slices.ContainsFunc(program.Inst, func(inst syntax.Inst) bool { return inst.Op == syntax.InstAltMatch }) {
		return nil
	}
	builder := &dfaBuilder{program: program, mode: mode, built: &dfa{caseWords: mode.caseWords}, ids: map[string]int32{}}
	if !builder.classify() {
		return nil
	}
	builder.add(dfaState{})
	for kind := range numberOfKinds {
		builder.built.starts[kind] = builder.add(builder.gather([]uint32{uint32(program.Start)}, kind, false))
	}
	for id := 1; id < len(builder.states); id++ {
		if len(builder.states) > maxStates {
			return nil
		}
		for class, sample := range builder.samples {
			builder.built.next[id*builder.built.numClasses+class] = builder.add(builder.step(builder.states[id], sample))
		}
	}
	return builder.built
}

// classify puts characters that every instruction, and every assertion of
// the program, treats alike in one class, and keeps one sample of each.
func (b *dfaBuilder) classify() bool {
	asksWord, asksNewline := false, false
	for _, inst := range b.program.Inst {
		if inst.Op == syntax.InstEmptyWidth {
			op := syntax.EmptyOp(inst.Arg)
			asksWord = asksWord || op&(syntax.EmptyWordBoundary|syntax.EmptyNoWordBoundary) != 0
			asksNewline = asksNewline || op&(syntax.EmptyBeginLine|syntax.EmptyEndLine) != 0
		}
	}
	signatures := map[string]uint8{}
	classOf := func(c rune) (uint8, bool) {
		var signature strings.Builder
		for index := range b.program.Inst {
			if matchesCharacter(&b.program.Inst[index], c) {
				signature.WriteByte('1')
			} else {
				signature.WriteByte('0')
			}
		}
		if asksWord && kindOf(c, b.mode.caseWords) == kindWord {
			signature.WriteByte('w')
		}
		if asksNewline && c == '\n' {
			signature.WriteByte('n')
		}
		class, known := signatures[signature.String()]
		if !known {
			if len(b.samples) >= noClass-1 {
				return 0, false
			}
			class = uint8(len(b.samples))
			signatures[signature.String()] = class
			b.samples = append(b.samples, c)
		}
		return class, true
	}
	for c := rune(0); c < utf8.RuneSelf; c++ {
		class, ok := classOf(c)
		if !ok {
			return false
		}
		b.built.classes[c] = class
	}
	for _, first := range b.runsAboveASCII() {
		class, ok := classOf(first)
		if !ok {
			return false
		}
		if last := len(b.built.aboveClasses) - 1; last >= 0 && b.built.aboveClasses[last] == class {
			continue
		}
		b.built.aboveASCII = append(b.built.aboveASCII, first)
		b.built.aboveClasses = append(b.built.aboveClasses, class)
	}
	b.built.endOfText = uint8(len(b.samples))
	b.samples = append(b.samples, endOfText)
	b.built.numClasses = len(b.samples)
	return true
}

// runsAboveASCII are the first characters of the runs beyond ASCII in which
// no instruction changes its mind: where a range of one begins or ends, or a
// character that case folds to a literal's.
func (b *dfaBuilder) runsAboveASCII() []rune {
	firsts := []rune{utf8.RuneSelf}
	if b.mode.caseWords {
		firsts = append(firsts, '\u017f', '\u017f'+1, '\u212a', '\u212a'+1)
	}
	bound := func(lo rune, hi rune) {
		firsts = append(firsts, max(lo, utf8.RuneSelf))
		if hi < unicode.MaxRune {
			firsts = append(firsts, max(hi+1, utf8.RuneSelf))
		}
	}
	for _, inst := range b.program.Inst {
		switch inst.Op {
		case syntax.InstRune:
			for index := 0; index+1 < len(inst.Rune); index += 2 {
				bound(inst.Rune[index], inst.Rune[index+1])
			}
			if len(inst.Rune) == 1 {
				bound(inst.Rune[0], inst.Rune[0])
				for folded := unicode.SimpleFold(inst.Rune[0]); folded != inst.Rune[0]; folded = unicode.SimpleFold(folded) {
					bound(folded, folded)
				}
			}
		case syntax.InstRune1:
			bound(inst.Rune[0], inst.Rune[0])
		}
	}
	slices.Sort(firsts)
	return slices.Compact(firsts)
}

func matchesCharacter(inst *syntax.Inst, c rune) bool {
	if c == endOfText {
		return false
	}
	switch inst.Op {
	case syntax.InstRune:
		return inst.MatchRune(c)
	case syntax.InstRune1:
		return c == inst.Rune[0]
	case syntax.InstRuneAny:
		return true
	case syntax.InstRuneAnyNotNL:
		return c != '\n'
	}
	return false
}

func (b *dfaBuilder) add(state dfaState) int32 {
	key := state.key()
	if id, known := b.ids[key]; known {
		return id
	}
	id := int32(len(b.states))
	b.ids[key] = id
	b.states = append(b.states, state)
	b.built.matching = append(b.built.matching, state.matching)
	b.built.next = append(b.built.next, make([]int32, b.built.numClasses)...)
	return id
}

// step is the state after a state reads the character c: the context
// between the two decides its assertions, a match its instructions reach
// ends before c, and the instructions that read c lead on.
func (b *dfaBuilder) step(state dfaState, c rune) dfaState {
	context := contextBetween(state.before, c, b.mode.caseWords)
	var reached []uint32
	matching := false
	seen := make([]bool, len(b.program.Inst))
	var follow func(pc uint32) bool
	follow = func(pc uint32) bool {
		if seen[pc] {
			return true
		}
		seen[pc] = true
		inst := &b.program.Inst[pc]
		switch inst.Op {
		case syntax.InstAlt:
			return follow(inst.Out) && follow(inst.Arg)
		case syntax.InstNop, syntax.InstCapture:
			return follow(inst.Out)
		case syntax.InstEmptyWidth:
			if syntax.EmptyOp(inst.Arg)&^context == 0 {
				return follow(inst.Out)
			}
		case syntax.InstMatch:
			matching = true
			return b.mode.longest
		default:
			if matchesCharacter(inst, c) {
				reached = append(reached, inst.Out)
			}
		}
		return true
	}
	for _, pc := range state.pending {
		if !follow(pc) {
			break
		}
	}
	matched := state.matched || matching
	if b.mode.unanchored && !matched && c != endOfText {
		reached = append(reached, uint32(b.program.Start))
	}
	next := b.gather(reached, kindOf(c, b.mode.caseWords), matched)
	next.matching = matching
	if len(next.pending) == 0 && !matching {
		return dfaState{}
	}
	return next
}

// gather is the state of the instructions from, in order of preference,
// after a character of the kind given. Where an assertion can be reached
// from them, it keeps them as they are, to follow them once a transition
// knows the character after, in one pass as regexp's machines do: a pass
// that already went through an instruction does not go through it again, so
// following a part of it early could change which way it prefers. Otherwise
// it keeps the instructions they lead to that read a character or match.
// Of the character before, it keeps what the assertions ask.
func (b *dfaBuilder) gather(from []uint32, kind int, matched bool) dfaState {
	state := dfaState{matched: matched}
	seen := make([]bool, len(b.program.Inst))
	var asks syntax.EmptyOp
	asserts := false
	var follow func(pc uint32)
	follow = func(pc uint32) {
		if seen[pc] {
			return
		}
		seen[pc] = true
		inst := &b.program.Inst[pc]
		switch inst.Op {
		case syntax.InstAlt:
			follow(inst.Out)
			follow(inst.Arg)
		case syntax.InstNop, syntax.InstCapture:
			follow(inst.Out)
		case syntax.InstFail:
		case syntax.InstEmptyWidth:
			asserts = true
			op := syntax.EmptyOp(inst.Arg)
			asks |= op & (syntax.EmptyBeginText | syntax.EmptyBeginLine)
			if op&(syntax.EmptyWordBoundary|syntax.EmptyNoWordBoundary) != 0 {
				asks |= wordBefore
			}
			follow(inst.Out)
		default:
			state.pending = append(state.pending, pc)
		}
	}
	for _, pc := range from {
		follow(pc)
	}
	if asserts {
		state.pending = state.pending[:0]
		clear(seen)
		for _, pc := range from {
			if !seen[pc] {
				seen[pc] = true
				state.pending = append(state.pending, pc)
			}
		}
	}
	state.before = kindBits(kind) & asks
	return state
}

// end is where the match a forward run finds from pos ends, and whether there
// is one.
func (d *dfa) end(s string, pos int) (end int, found bool) {
	state := d.starts[d.kindBefore(s, pos)]
	end = -1
	at := pos
	for at < len(s) && state != dead {
		class, width := d.classes[s[at]&(utf8.RuneSelf-1)], 1
		if s[at] >= utf8.RuneSelf {
			class, width = d.classAt(s, at)
		}
		state = d.next[int(state)*d.numClasses+int(class)]
		if d.matching[state] {
			end = at
		}
		at += width
	}
	if state != dead && d.matching[d.next[int(state)*d.numClasses+int(d.endOfText)]] {
		end = len(s)
	}
	return end, end >= 0
}

// start is, for a dfa of the reversed pattern run backwards from end, the
// earliest position from pos on where a match ending at end begins, and
// whether the run could tell: false where it met a byte that is not UTF-8.
func (d *dfa) start(s string, pos int, end int) (start int, decided bool) {
	state := d.starts[d.kindAfter(s, end)]
	start = -1
	at := end
	for at > pos && state != dead {
		class, width := d.classes[s[at-1]&(utf8.RuneSelf-1)], 1
		if s[at-1] >= utf8.RuneSelf {
			if class, width = d.classBefore(s, at); width == 0 {
				return 0, false
			}
		}
		state = d.next[int(state)*d.numClasses+int(class)]
		if d.matching[state] {
			start = at
		}
		at -= width
	}
	if state != dead {
		class := d.endOfText
		if pos > 0 {
			if class, _ = d.classBefore(s, pos); class == noClass {
				class = d.classOf(utf8.RuneError)
			}
		}
		if d.matching[d.next[int(state)*d.numClasses+int(class)]] {
			start = pos
		}
	}
	return start, start >= 0
}

// noClass is classBefore's answer for a byte that is not UTF-8.
const noClass = 255

// classAt is the class of the character beyond ASCII at pos, and its width,
// as regexp reads it: a byte that is not UTF-8 reads as U+FFFD.
func (d *dfa) classAt(s string, pos int) (uint8, int) {
	r, width := utf8.DecodeRuneInString(s[pos:])
	return d.classOf(r), width
}

// classBefore is the class of the character before pos, and its width, or
// noClass and 0 for a byte that is not UTF-8, which read forwards might
// belong to another character.
func (d *dfa) classBefore(s string, pos int) (uint8, int) {
	if c := s[pos-1]; c < utf8.RuneSelf {
		return d.classes[c], 1
	}
	r, width := utf8.DecodeLastRuneInString(s[:pos])
	if r == utf8.RuneError && width == 1 {
		return noClass, 0
	}
	return d.classOf(r), width
}

func (d *dfa) classOf(r rune) uint8 {
	if r < utf8.RuneSelf {
		return d.classes[r]
	}
	low, high := 0, len(d.aboveASCII)
	for high-low > 1 {
		middle := (low + high) / 2
		if d.aboveASCII[middle] <= r {
			low = middle
		} else {
			high = middle
		}
	}
	return d.aboveClasses[low]
}

// kindBefore is the kind of the character before pos.
func (d *dfa) kindBefore(s string, pos int) int {
	if pos == 0 {
		return kindStartOfText
	}
	if c := s[pos-1]; c < utf8.RuneSelf {
		return int(asciiKinds[c])
	}
	if d.caseWords {
		r, _ := utf8.DecodeLastRuneInString(s[:pos])
		return kindOf(r, true)
	}
	return kindOther
}

// kindAfter is the kind of the character at pos, which a backward run reads
// before it, the end of the text being its start.
func (d *dfa) kindAfter(s string, pos int) int {
	if pos == len(s) {
		return kindStartOfText
	}
	if c := s[pos]; c < utf8.RuneSelf {
		return int(asciiKinds[c])
	}
	if d.caseWords {
		r, _ := utf8.DecodeRuneInString(s[pos:])
		return kindOf(r, true)
	}
	return kindOther
}

// reversed is the pattern that matches the reverse of what re matches: its
// assertions about the start look at the end, and the other way round.
func reversed(re *syntax.Regexp) *syntax.Regexp {
	copied := *re
	switch re.Op {
	case syntax.OpBeginLine:
		copied.Op = syntax.OpEndLine
		return &copied
	case syntax.OpEndLine:
		copied.Op = syntax.OpBeginLine
		return &copied
	case syntax.OpBeginText:
		copied.Op = syntax.OpEndText
		return &copied
	case syntax.OpEndText:
		copied.Op = syntax.OpBeginText
		return &copied
	case syntax.OpLiteral:
		copied.Rune = make([]rune, len(re.Rune))
		for index, r := range re.Rune {
			copied.Rune[len(re.Rune)-1-index] = r
		}
		return &copied
	}
	copied.Sub = make([]*syntax.Regexp, len(re.Sub))
	for index, sub := range re.Sub {
		copied.Sub[index] = reversed(sub)
	}
	if re.Op == syntax.OpConcat {
		slices.Reverse(copied.Sub)
	}
	return &copied
}

// wholeGroup is whether the pattern, past a leading `^`, is one group that
// holds no other: its span is then the match's own.
func wholeGroup(re *syntax.Regexp) bool {
	if re.Op == syntax.OpConcat && len(re.Sub) == 2 && re.Sub[0].Op == syntax.OpBeginText {
		re = re.Sub[1]
	}
	return re.Op == syntax.OpCapture && re.Cap == 1 && re.Sub[0].MaxCap() == 0
}
