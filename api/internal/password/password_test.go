package password

import "testing"

func TestVerify(t *testing.T) {
	h := Hash("ถูกต้องแน่นอน")
	if h == Hash("ถูกต้องแน่นอน") {
		t.Error("two hashes of one password must differ")
	}
	for _, c := range []struct {
		pw, hash string
		want     bool
	}{{"ถูกต้องแน่นอน", h, true}, {"wrong", h, false}, {"no such account", "", false}, {"x", "broken", false}, {"", h, false}} {
		if got := Verify(c.pw, c.hash); got != c.want {
			t.Errorf("Verify(%q, %.12q) = %v", c.pw, c.hash, got)
		}
	}
	if !Valid(Temporary()) || Valid("123456789") || !Valid("ก่อนเข้าทำงาน") {
		t.Error("length rule")
	}
}
