package prim

import "strings"

// searchText is strings.Index(s, pattern), quicker where the pattern starts
// with a byte the text is full of. strings.Index skips to each occurrence of
// the pattern's first byte, and a text that holds little else, a run of the
// same letter or of spaces, has it check the pattern at nearly every byte.
// searchText skips instead to each occurrence of the byte of the pattern that
// is least common in text, which a search for "absent" in a run of "a" never
// meets, and checks the pattern around it. Where even that byte turns up
// often, it hands the rest of the search back to strings.Index.
func searchText(s string, pattern string) int {
	if len(pattern) < 2 || len(s) < 64 {
		return strings.Index(s, pattern)
	}
	rare := rarestByteOffset(pattern)
	from, misses := 0, 0
	for {
		found := strings.IndexByte(s[from+rare:], pattern[rare])
		if found < 0 {
			return -1
		}
		candidate := from + found
		if candidate+len(pattern) > len(s) {
			return -1
		}
		if s[candidate:candidate+len(pattern)] == pattern {
			return candidate
		}
		from = candidate + 1
		misses++
		if misses > 8 && misses*16 > from {
			rest := strings.Index(s[from:], pattern)
			if rest < 0 {
				return -1
			}
			return from + rest
		}
	}
}

// rarestByteOffset is the offset in pattern of its byte that is least common
// in text, the first of equally rare ones.
func rarestByteOffset(pattern string) int {
	rarest := 0
	for offset := 1; offset < len(pattern); offset++ {
		if byteCommonness[pattern[offset]] < byteCommonness[pattern[rarest]] {
			rarest = offset
		}
	}
	return rarest
}

// byteCommonness ranks bytes by how often they appear in text and code: the
// space, then lowercase letters by their frequency in English, then digits,
// common punctuation, capitals, the rest of ASCII, and above it every byte of
// a multi-byte character as the rarest.
var byteCommonness = func() [256]uint8 {
	var ranks [256]uint8
	byCommonness := " etaoinsrhldcumfpgwybvkxjqz0123456789_.,-()=;:'\"/\n\tETAOINSRHLDCUMFPGWYBVKXJQZ"
	for at := range len(byCommonness) {
		ranks[byCommonness[at]] = uint8(255 - at)
	}
	for b := range 128 {
		if ranks[b] == 0 {
			ranks[b] = 255 - uint8(len(byCommonness))
		}
	}
	return ranks
}()
