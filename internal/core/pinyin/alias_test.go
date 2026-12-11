package pinyin

import (
	"strings"
	"testing"
)

func TestDerive(t *testing.T) {
	for _, tc := range []struct{ text, full, initials string }{
		{"会议纪要", "huiyijiyao", "hyjy"}, {"重庆银行门口", "chongqingyinhangmenkou", "cqyhmk"}, {"女生", "nvsheng", "ns"},
		{"A会\x00议🙂かな9", "huiyi", "hy"}, {"ABC", "", ""}, {strings.Repeat("🙂", 999) + "中台", "zhong", "z"},
	} {
		a := Derive(tc.text)
		if a.Full != tc.full || a.Initials != tc.initials {
			t.Errorf("%q: got %+v", tc.text, a)
		}
	}
}
