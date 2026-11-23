package creation

import "testing"

func TestLegacyCompilerProofRemainsStable(t *testing.T) {
	out, err := CompileShots(shotCompilerFixture())
	if err != nil {
		t.Fatal(err)
	}
	if out.Digest != "8491b6f6a5fcfd935612b74188b4ee04462ac93a9e11e702fc698b50fc710e7b" || out.Shots[0].Digest != "e11c61a56fe890ec5eb21180089b13335a00011d269a72428372080b60e5fe90" {
		t.Fatal("legacy compiler proof changed", out.Digest, out.Shots[0].Digest)
	}
}
