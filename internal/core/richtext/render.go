// Package richtext renders untrusted clipboard text for local previews.
package richtext

import (
	"bytes"
	"fmt"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"html"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
)

var allowed = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "div", "span", "br", "hr", "strong", "b", "em", "i", "u", "s", "del", "blockquote", "pre", "code", "ul", "ol", "li", "table", "thead", "tbody", "tr", "th", "td", "h1", "h2", "h3", "h4", "h5", "h6", "sup", "sub")
	return p
}()

func HTML(source string) string { return allowed.Sanitize(source) }
func Markdown(source string) string {
	var w bytes.Buffer
	if goldmark.Convert([]byte(source), &w) != nil {
		return html.EscapeString(source)
	}
	return HTML(w.String())
}

// RTF 保留基本字符样式和段落。控制字只负责调整状态，不会直接变成 HTML。
func renderRTF(source string) (plain, formatted string) {
	type state struct {
		skip, bold, italic, underline, strike bool
		uc, codepage                          int
	}
	st := state{uc: 1, codepage: 1252}
	var stack []state
	var text, markup strings.Builder
	var chars []uint16
	var encoded []byte
	decoder := func() {
		if len(encoded) == 0 {
			return
		}
		var enc encoding.Encoding = charmap.Windows1252
		switch st.codepage {
		case 936:
			enc = simplifiedchinese.GBK
		case 950:
			enc = traditionalchinese.Big5
		case 1251:
			enc = charmap.Windows1251
		}
		data, err := enc.NewDecoder().Bytes(encoded)
		if err == nil {
			chars = append(chars, utf16.Encode([]rune(string(data)))...)
		}
		encoded = encoded[:0]
	}
	flush := func() {
		decoder()
		if len(chars) == 0 {
			return
		}
		run := string(utf16.Decode(chars))
		chars = chars[:0]
		text.WriteString(run)
		s := html.EscapeString(run)
		if st.bold {
			s = "<strong>" + s + "</strong>"
		}
		if st.italic {
			s = "<em>" + s + "</em>"
		}
		if st.underline {
			s = "<u>" + s + "</u>"
		}
		if st.strike {
			s = "<s>" + s + "</s>"
		}
		markup.WriteString(s)
	}
	skip := 0
	for i := 0; i < len(source); {
		b := source[i]
		i++
		switch b {
		case '{':
			flush()
			stack = append(stack, st)
		case '}':
			flush()
			if len(stack) > 0 {
				st = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
		case '\r', '\n':
		case '\\':
			if i == len(source) {
				break
			}
			b = source[i]
			i++
			if b == '*' {
				flush()
				st.skip = true
				continue
			}
			if b == '\'' && i+2 <= len(source) {
				n, err := strconv.ParseUint(source[i:i+2], 16, 8)
				i += 2
				if skip > 0 {
					skip--
				} else if !st.skip && err == nil {
					encoded = append(encoded, byte(n))
				}
				continue
			}
			decoder()
			if b < 'a' || b > 'z' {
				if skip > 0 {
					skip--
				} else if !st.skip {
					switch b {
					case '\\', '{', '}':
						chars = append(chars, uint16(b))
					case '~':
						chars = append(chars, ' ')
					}
				}
				continue
			}
			a := i - 1
			for i < len(source) && source[i] >= 'a' && source[i] <= 'z' {
				i++
			}
			word := source[a:i]
			a = i
			if i < len(source) && source[i] == '-' {
				i++
			}
			for i < len(source) && source[i] >= '0' && source[i] <= '9' {
				i++
			}
			toggle := a == i || source[a:i] != "0"
			n, _ := strconv.Atoi(source[a:i])
			if i < len(source) && source[i] == ' ' {
				i++
			}
			switch word {
			case "fonttbl", "colortbl", "stylesheet", "info", "pict", "object", "header", "footer", "fldinst":
				flush()
				st.skip = true
			case "bin":
				i += min(max(n, 0), len(source)-i)
			case "ansicpg":
				st.codepage = n
			case "uc":
				st.uc = max(n, 0)
			case "u":
				if !st.skip {
					chars = append(chars, uint16(n))
					skip = st.uc
				}
			case "par", "line":
				if !st.skip {
					chars = append(chars, '\n')
				}
			case "tab":
				if !st.skip {
					chars = append(chars, '\t')
				}
			case "b":
				flush()
				st.bold = toggle
			case "i":
				flush()
				st.italic = toggle
			case "ul":
				flush()
				st.underline = toggle
			case "ulnone":
				flush()
				st.underline = false
			case "strike":
				flush()
				st.strike = toggle
			case "plain":
				flush()
				st.bold = false
				st.italic = false
				st.underline = false
				st.strike = false
			}
		default:
			r, n := utf8.DecodeRuneInString(source[i-1:])
			i += n - 1
			if skip > 0 {
				skip--
				continue
			}
			if st.skip {
				continue
			}
			if r == utf8.RuneError && n == 1 {
				encoded = append(encoded, b)
			} else {
				decoder()
				chars = utf16.AppendRune(chars, r)
			}
		}
	}
	flush()
	return strings.TrimSpace(text.String()), "<pre>" + markup.String() + "</pre>"
}
func RTFText(source string) string { plain, _ := renderRTF(source); return plain }
func Preview(kind, source, plain, mode string) string {
	if mode == "source" {
		return "<pre>" + html.EscapeString(source) + "</pre>"
	}
	if mode == "markdown" {
		return Markdown(plain)
	}
	if kind == "html" {
		return HTML(source)
	}
	if kind == "rtf" && strings.HasPrefix(strings.TrimSpace(source), `{\rtf`) {
		if text, formatted := renderRTF(source); text != "" {
			return formatted
		}
	}
	return fmt.Sprintf("<pre>%s</pre>", html.EscapeString(plain))
}
