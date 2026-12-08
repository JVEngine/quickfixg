package codec

// The Append* functions encode FAST primitives onto dst and return it.

// AppendPMap encodes presence bits (MSB first), trimming trailing zero bytes
// as allowed by the spec while always emitting at least one byte.
func AppendPMap(dst []byte, bits []bool) []byte {
	n := (len(bits) + 6) / 7
	if n == 0 {
		n = 1
	}
	start := len(dst)
	dst = append(dst, make([]byte, n)...)
	for i, set := range bits {
		if set {
			dst[start+i/7] |= 0x40 >> uint(i%7)
		}
	}
	for n > 1 && dst[start+n-1] == 0 {
		n--
	}
	dst = dst[:start+n]
	dst[len(dst)-1] |= 0x80
	return dst
}

func AppendUint64(dst []byte, v uint64) []byte {
	var tmp [10]byte
	i := len(tmp) - 1
	tmp[i] = byte(v&0x7F) | 0x80
	for v >>= 7; v != 0; v >>= 7 {
		i--
		tmp[i] = byte(v & 0x7F)
	}
	return append(dst, tmp[i:]...)
}

func AppendNullableUint64(dst []byte, v uint64, ok bool) []byte {
	if !ok {
		return append(dst, 0x80)
	}
	return AppendUint64(dst, v+1)
}

func AppendInt64(dst []byte, v int64) []byte {
	var tmp [10]byte
	i := len(tmp) - 1
	tmp[i] = byte(v&0x7F) | 0x80
	v >>= 7
	for {
		// Stop once the rest is pure sign extension and the sign bit (0x40)
		// of the most recently written byte already matches it.
		last := tmp[i] & 0x7F
		if (v == 0 && last&0x40 == 0) || (v == -1 && last&0x40 != 0) {
			break
		}
		i--
		tmp[i] = byte(v & 0x7F)
		v >>= 7
	}
	return append(dst, tmp[i:]...)
}

func AppendNullableInt64(dst []byte, v int64, ok bool) []byte {
	if !ok {
		return append(dst, 0x80)
	}
	if v >= 0 {
		v++
	}
	return AppendInt64(dst, v)
}

// appendASCII handles the zero-byte escaping rules: an all-zero (or empty)
// string needs `extra` additional leading zero bytes to stay distinguishable.
func appendASCII(dst []byte, s string, extra int) []byte {
	zero := true
	for i := 0; i < len(s); i++ {
		if s[i] != 0 {
			zero = false
			break
		}
	}
	if zero {
		for i := 0; i < len(s)+extra-1; i++ {
			dst = append(dst, 0)
		}
		return append(dst, 0x80)
	}
	dst = append(dst, s...)
	dst[len(dst)-1] |= 0x80
	return dst
}

func AppendASCII(dst []byte, s string) []byte { return appendASCII(dst, s, 1) }

func AppendNullableASCII(dst []byte, s string, ok bool) []byte {
	if !ok {
		return append(dst, 0x80)
	}
	return appendASCII(dst, s, 2)
}

func AppendBytes(dst []byte, b []byte) []byte {
	return append(AppendUint64(dst, uint64(len(b))), b...)
}

func AppendNullableBytes(dst []byte, b []byte, ok bool) []byte {
	if !ok {
		return append(dst, 0x80)
	}
	return append(AppendNullableUint64(dst, uint64(len(b)), true), b...)
}
