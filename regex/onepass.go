package regex

import (
	"regexp/syntax"
	"unicode/utf8"
)

// Once the dfas know where a match starts and ends, the groups of a one-pass
// pattern take a single walk along it: at every choice, the next character
// tells which way the match goes, or, at the end, which way reaches the
// match. A pattern is one-pass where, at every choice, the characters each
// way can read first are different, and at most one way reaches the match
// without reading any. Then exactly one way through the pattern reads the
// match's text, so the walk finds the backtracker's groups.
type choice struct {
	firstOut   asciiSet
	firstArg   asciiSet
	outMatches bool
	argMatches bool
}

// findChoices fills the choices of a one-pass pattern, and reports whether
// it is one.
func (p *program) findChoices() bool {
	p.choices = make([]choice, len(p.instructions))
	for pc, inst := range p.instructions {
		if inst.op != syntax.InstAlt {
			continue
		}
		var made choice
		made.firstOut, made.outMatches = p.firstCharacters(inst.out)
		made.firstArg, made.argMatches = p.firstCharacters(inst.arg)
		overlap := made.firstOut[0]&made.firstArg[0] | made.firstOut[1]&made.firstArg[1]
		if overlap != 0 || made.outMatches && made.argMatches {
			p.choices = nil
			return false
		}
		p.choices[pc] = made
	}
	return true
}

// firstCharacters are the ASCII characters the pattern can read first from
// pc, and whether it can reach the match reading none.
func (p *program) firstCharacters(from uint32) (first asciiSet, matches bool) {
	seen := make([]bool, len(p.instructions))
	pending := []uint32{from}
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
		case syntax.InstNop, syntax.InstCapture, syntax.InstEmptyWidth:
			pending = append(pending, inst.out)
		case syntax.InstMatch:
			matches = true
		case syntax.InstFail:
		default:
			for c := rune(0); c < utf8.RuneSelf; c++ {
				if matchesCharacter(inst.inst, c) {
					first.add(c)
				}
			}
		}
	}
	return first, matches
}

// walkGroups records in caps the groups of the match of s[start:end], and
// reports false where the walk cannot tell them or the match holds a
// character beyond ASCII.
func (p *program) walkGroups(s string, start int, end int, caps []int) bool {
	for index := start; index < end; index++ {
		if s[index] >= utf8.RuneSelf {
			return false
		}
	}
	caps[0], caps[1] = start, end
	pc, pos := p.start, start
	for steps := 0; steps <= len(p.instructions)*(end-start+1); steps++ {
		inst := &p.instructions[pc]
		switch inst.op {
		case syntax.InstAlt:
			made := &p.choices[pc]
			switch {
			case pos == end && made.outMatches:
				pc = inst.out
			case pos == end && made.argMatches:
				pc = inst.arg
			case pos < end && made.firstOut.has(s[pos]):
				pc = inst.out
			case pos < end && made.firstArg.has(s[pos]):
				pc = inst.arg
			default:
				return false
			}
		case syntax.InstCapture:
			if inst.arg < uint32(len(caps)) {
				caps[inst.arg] = pos
			}
			pc = inst.out
		case syntax.InstNop:
			pc = inst.out
		case syntax.InstEmptyWidth:
			if syntax.EmptyOp(inst.arg)&^p.context(s, pos) != 0 {
				return false
			}
			pc = inst.out
		case syntax.InstMatch:
			return pos == end
		case syntax.InstRune, syntax.InstRune1, syntax.InstRuneAny, syntax.InstRuneAnyNotNL:
			if pos == end || !inst.readsASCII(s[pos]) {
				return false
			}
			pos++
			pc = inst.out
		default:
			return false
		}
	}
	return false
}

// readsASCII is whether the instruction, one that reads a character, reads c.
func (inst *instruction) readsASCII(c byte) bool {
	switch inst.op {
	case syntax.InstRune:
		return inst.ascii.has(c)
	case syntax.InstRune1:
		return rune(c) == inst.inst.Rune[0]
	case syntax.InstRuneAny:
		return true
	}
	return c != '\n'
}
