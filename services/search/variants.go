package main

import "strings"

// Варианты запроса: Meilisearch сам исправляет опечатки, а неверную раскладку
// («rbyj» → «кино») и транслитерацию («kino» → «кино», «Кино» → «kino») мы
// добавляем словарями (этап 2: поиск с опечатками, транслитерацией и раскладкой).

var enToRu = map[rune]rune{
	'q': 'й', 'w': 'ц', 'e': 'у', 'r': 'к', 't': 'е', 'y': 'н', 'u': 'г', 'i': 'ш', 'o': 'щ', 'p': 'з', '[': 'х', ']': 'ъ',
	'a': 'ф', 's': 'ы', 'd': 'в', 'f': 'а', 'g': 'п', 'h': 'р', 'j': 'о', 'k': 'л', 'l': 'д', ';': 'ж', '\'': 'э',
	'z': 'я', 'x': 'ч', 'c': 'с', 'v': 'м', 'b': 'и', 'n': 'т', 'm': 'ь', ',': 'б', '.': 'ю', '`': 'ё',
}

var ruToEn = func() map[rune]rune {
	m := map[rune]rune{}
	for k, v := range enToRu {
		m[v] = k
	}
	return m
}()

// SwapLayout переводит текст, набранный не в той раскладке.
func SwapLayout(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if v, ok := enToRu[r]; ok {
			b.WriteRune(v)
		} else if v, ok := ruToEn[r]; ok {
			b.WriteRune(v)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var cyrToLat = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "yo", 'ж': "zh", 'з': "z", 'и': "i", 'й': "y",
	'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f",
	'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
	// казахские буквы
	'ә': "a", 'ғ': "g", 'қ': "k", 'ң': "n", 'ө': "o", 'ұ': "u", 'ү': "u", 'һ': "h", 'і': "i",
}

// ToLatin — кириллица → латиница.
func ToLatin(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if v, ok := cyrToLat[r]; ok {
			b.WriteString(v)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Сначала длинные сочетания, потом одиночные буквы.
var latToCyr = []struct{ lat, cyr string }{
	{"shch", "щ"}, {"sch", "щ"}, {"zh", "ж"}, {"kh", "х"}, {"ts", "ц"}, {"tz", "ц"}, {"ch", "ч"}, {"sh", "ш"},
	{"yu", "ю"}, {"ju", "ю"}, {"ya", "я"}, {"ja", "я"}, {"yo", "ё"}, {"jo", "ё"}, {"ye", "е"},
	{"a", "а"}, {"b", "б"}, {"c", "к"}, {"d", "д"}, {"e", "е"}, {"f", "ф"}, {"g", "г"}, {"h", "х"}, {"i", "и"},
	{"j", "й"}, {"k", "к"}, {"l", "л"}, {"m", "м"}, {"n", "н"}, {"o", "о"}, {"p", "п"}, {"q", "к"}, {"r", "р"},
	{"s", "с"}, {"t", "т"}, {"u", "у"}, {"v", "в"}, {"w", "в"}, {"x", "кс"}, {"y", "й"}, {"z", "з"},
}

// ToCyrillic — латиница → кириллица («kino» → «кино», «tsoy» → «цой»).
func ToCyrillic(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for i := 0; i < len(s); {
		matched := false
		for _, p := range latToCyr {
			if strings.HasPrefix(s[i:], p.lat) {
				// «y» после гласной — «й», в начале слова перед гласной уже покрыто сочетаниями
				b.WriteString(p.cyr)
				i += len(p.lat)
				matched = true
				break
			}
		}
		if !matched {
			r := []rune(s[i:])[0]
			b.WriteRune(r)
			i += len(string(r))
		}
	}
	return b.String()
}

func hasCyr(s string) bool {
	for _, r := range s {
		if r >= 'а' && r <= 'я' || r == 'ё' || r >= 'А' && r <= 'Я' {
			return true
		}
	}
	return false
}

func hasLat(s string) bool {
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' {
			return true
		}
	}
	return false
}

// Variants — исходный запрос первым, затем исправленная раскладка и транслитерация.
func Variants(q string) []string {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	out := []string{q}
	add := func(v string) {
		v = strings.TrimSpace(v)
		for _, x := range out {
			if strings.EqualFold(x, v) {
				return
			}
		}
		if v != "" {
			out = append(out, v)
		}
	}
	add(SwapLayout(q))
	if hasLat(q) {
		add(ToCyrillic(q))
	}
	if hasCyr(q) {
		add(ToLatin(q))
	}
	return out
}
