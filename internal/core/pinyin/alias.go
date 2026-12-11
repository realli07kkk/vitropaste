// Package pinyin 从检索文本的前 1000 个 Unicode 字符生成全拼和首字母。
package pinyin

import (
	_ "embed"
	"strings"
	"unicode"
	"unicode/utf8"

	phonetic "github.com/mozillazg/go-pinyin"
)

const Version = 1
const MaxRunes = 1000

//go:embed pinyin_phrases.txt
var dictionary string

type Alias struct{ Full, Initials string }

var phrases = func() map[string]Alias {
	out := make(map[string]Alias)
	for line := range strings.SplitSeq(strings.TrimSpace(dictionary), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 3 || len(parts) > 5 || len(parts)-1 != utf8.RuneCountInString(parts[0]) {
			panic("invalid pinyin phrase: " + line)
		}
		var initials strings.Builder
		for _, s := range parts[1:] {
			initials.WriteByte(s[0])
		}
		out[parts[0]] = Alias{strings.Join(parts[1:], ""), initials.String()}
	}
	return out
}()

var normalize = strings.NewReplacer("ü", "v", "ê", "e")
var pronunciation = phonetic.NewArgs()

func Derive(source string) Alias {
	// 先截前缀再转换，避免为长文本分配等长的 rune 切片。
	n := 0
	for i := range source {
		if n == MaxRunes {
			source = source[:i]
			break
		}
		n++
	}
	chars := []rune(source)
	var full, initials strings.Builder
	for i := 0; i < len(chars); {
		if !unicode.Is(unicode.Han, chars[i]) {
			i++
			continue
		}
		matched := false
		for length := min(4, len(chars)-i); length >= 2; length-- {
			if a, ok := phrases[string(chars[i:i+length])]; ok {
				full.WriteString(a.Full)
				initials.WriteString(a.Initials)
				i += length
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		sounds := phonetic.SinglePinyin(chars[i], pronunciation)
		if len(sounds) > 0 {
			s := normalize.Replace(sounds[0])
			if s != "" {
				full.WriteString(s)
				initials.WriteByte(s[0])
			}
		}
		i++
	}
	return Alias{full.String(), initials.String()}
}
