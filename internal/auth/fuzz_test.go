package auth

import "testing"

func FuzzKeys(f *testing.F) {
	f.Add([]byte("$argon2id$v=19$m=19456,t=2,p=1$YWFhYWFhYWE$YWFhYWFhYWE"))
	f.Add([]byte{0x30, 0x59, 0x30, 0x13})
	f.Fuzz(func(_ *testing.T, b []byte) {
		_, _, _, _ = parsePHC(string(b))
		_, _ = readKey(b)
	})
}
