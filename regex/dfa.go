package regex

import (
	"regexp/syntax"
	"strings"
	"unicode/utf8"
)

// A dfa finds where a match ends, or, run backwards, where it starts, a
// table lookup per character, for a pattern over ASCII text. It is built
// whole when the pattern is compiled, from the sets of instructions the
// backtracker could be at after each character, in the backtracker's order of
// preference: the states. Where a state's instructions reach a match, the
// ones it prefers less are dropped, so the last position a forward run
// passes through a matching state is where the backtracker's match would
// end (RE2's leftmost-first DFA). A run that is not anchored starts the
// pattern afresh at each character until it has seen a match.
//
// Only `^` is an assertion it knows, true at the start of the text. A
// pattern with any other assertion, or more states than maxStates, has no
// dfa, and a run that meets a character beyond ASCII gives up, leaving the
// search to the backtracker.
type dfa struct {
	classes    [utf8.RuneSelf]uint8
	numClasses int
	// next is the state after each state and class of character, and
	// matching whether each state has reached a match.
	next     []int32
	matching []bool
	// atStart is the state a run begins in at the start of the text, and
	// later the one it begins in anywhere else.
	atStart int32
	later   int32
}

const (
	maxStates = 2000
	dead      = int32(0)
)

type dfaMode struct {
	// longest keeps every instruction after a match, for the longest one.
	longest bool
	// unanchored starts the pattern again at every character.
	unanchored bool
}

type dfaState struct {
	instructions []uint32
	matching     bool
	// matched is whether the run has reached a match before, after which it
	// starts nothing new.
	matched bool
}

func (state dfaState) key() string {
	var key strings.Builder
	for _, pc := range state.instructions {
		key.WriteRune(rune(pc) + 1)
	}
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
	samples []rune
}

// newDFA builds the dfa of a program, or nil where it cannot.
func newDFA(program *syntax.Prog, mode dfaMode) *dfa {
	for _, inst := range program.Inst {
		switch inst.Op {
		case syntax.InstAltMatch:
			return nil
		case syntax.InstEmptyWidth:
			if syntax.EmptyOp(inst.Arg) != syntax.EmptyBeginText {
				return nil
			}
		}
	}
	builder := &dfaBuilder{program: program, mode: mode, built: &dfa{}, ids: map[string]int32{}}
	builder.classify()
	builder.add(dfaState{})
	starts := []uint32{uint32(program.Start)}
	builder.built.atStart = builder.add(builder.closure(starts, true, false))
	builder.built.later = builder.add(builder.closure(starts, false, false))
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

// classify puts ASCII characters that every instruction treats alike in one
// class, and keeps one sample of each.
func (b *dfaBuilder) classify() {
	signatures := map[string]uint8{}
	for c := rune(0); c < utf8.RuneSelf; c++ {
		var signature strings.Builder
		for index := range b.program.Inst {
			if matchesCharacter(&b.program.Inst[index], c) {
				signature.WriteByte('1')
			} else {
				signature.WriteByte('0')
			}
		}
		class, known := signatures[signature.String()]
		if !known {
			class = uint8(len(b.samples))
			signatures[signature.String()] = class
			b.samples = append(b.samples, c)
		}
		b.built.classes[c] = class
	}
	b.built.numClasses = len(b.samples)
}

func matchesCharacter(inst *syntax.Inst, c rune) bool {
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

// step is the state after a state reads the character c.
func (b *dfaBuilder) step(state dfaState, c rune) dfaState {
	var reached []uint32
	for _, pc := range state.instructions {
		if inst := &b.program.Inst[pc]; matchesCharacter(inst, c) {
			reached = append(reached, inst.Out)
		}
	}
	matched := state.matched || state.matching
	if b.mode.unanchored && !matched {
		reached = append(reached, uint32(b.program.Start))
	}
	next := b.closure(reached, false, matched)
	if len(next.instructions) == 0 && !next.matching {
		return dfaState{}
	}
	return next
}

// closure follows the instructions that read nothing, in order of
// preference, to the ones that read a character, and stops at a match unless
// the mode wants the longest.
func (b *dfaBuilder) closure(from []uint32, atStart bool, matched bool) dfaState {
	state := dfaState{matched: matched}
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
			if atStart {
				return follow(inst.Out)
			}
		case syntax.InstMatch:
			state.matching = true
			return b.mode.longest
		case syntax.InstFail:
		default:
			state.instructions = append(state.instructions, pc)
		}
		return true
	}
	for _, pc := range from {
		if !follow(pc) {
			break
		}
	}
	return state
}

// end is where the match a forward run finds from pos ends, whether there is
// one, and whether the run could tell: false where it met a character beyond
// ASCII.
func (d *dfa) end(s string, pos int) (end int, found bool, decided bool) {
	state := d.later
	if pos == 0 {
		state = d.atStart
	}
	end = -1
	if d.matching[state] {
		end = pos
	}
	for at := pos; at < len(s) && state != dead; at++ {
		c := s[at]
		if c >= utf8.RuneSelf {
			return 0, false, false
		}
		state = d.next[int(state)*d.numClasses+int(d.classes[c])]
		if d.matching[state] {
			end = at + 1
		}
	}
	return end, end >= 0, true
}

// start is, for a dfa of the reversed pattern run backwards from end, the
// earliest position from pos on where a match ending at end begins.
func (d *dfa) start(s string, pos int, end int) (start int, decided bool) {
	state := d.later
	start = -1
	if d.matching[state] {
		start = end
	}
	for at := end; at > pos && state != dead; at-- {
		c := s[at-1]
		if c >= utf8.RuneSelf {
			return 0, false
		}
		state = d.next[int(state)*d.numClasses+int(d.classes[c])]
		if d.matching[state] {
			start = at - 1
		}
	}
	return start, start >= 0
}

// reversed is the pattern that matches the reverse of what re matches, or
// nil where re holds an assertion, whose sense reversing would change.
func reversed(re *syntax.Regexp) *syntax.Regexp {
	copied := *re
	switch re.Op {
	case syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText,
		syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return nil
	case syntax.OpLiteral:
		copied.Rune = make([]rune, len(re.Rune))
		for index, r := range re.Rune {
			copied.Rune[len(re.Rune)-1-index] = r
		}
		return &copied
	}
	copied.Sub = make([]*syntax.Regexp, len(re.Sub))
	for index, sub := range re.Sub {
		reversedSub := reversed(sub)
		if reversedSub == nil {
			return nil
		}
		copied.Sub[index] = reversedSub
	}
	if re.Op == syntax.OpConcat {
		for left, right := 0, len(copied.Sub)-1; left < right; left, right = left+1, right-1 {
			copied.Sub[left], copied.Sub[right] = copied.Sub[right], copied.Sub[left]
		}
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
