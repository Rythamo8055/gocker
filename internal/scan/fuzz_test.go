package scan

import "testing"

// Images and projects come from anybody. Whatever is in them, looking at them must not stop Gocker.
func FuzzFilesOfStrangers(f *testing.F) {
	f.Add([]byte("FROM a:1 AS b\nRUN x \\\n && y\nCOPY --from=b [\"a b\", \"c\"]\n"))
	f.Add([]byte("DIRC\x00\x00\x00\x02\x00\x00\x00\x01"))
	f.Add([]byte("DIRC\x00\x00\x00\x04\xff\xff\xff\xff"))
	f.Add([]byte("\x00\x00\x00\x01\x00\x00\x00\x04\x00\x00\x03\xe8\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00\x01gcc\x00"))
	f.Add([]byte("postgres://a:b@c/d mysql://"))
	f.Add([]byte("ID=alpine\nVERSION_ID=\"3.22\"\n"))
	f.Fuzz(func(_ *testing.T, b []byte) {
		readHeader(b)
		for _, hash := range []int{20, 32} {
			_, _ = parseIndex(b, hash)
		}
		s := string(b)
		parseDockerfile(s)
		readSystem(s)
		yamlLine(s)
		splitAt(s)
		if len(b) >= 2 {
			fromUTF16(b)
		}
		for i := range occurrences(b, "://") {
			databaseURL(b, i)
		}
	})
}
