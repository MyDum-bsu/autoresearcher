package paper

import (
	"fmt"
	"strings"
	"testing"
)

const defenseTarget = "Solution.main"
const defenseSHA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
const questions = `- **Вопрос 1:** Как следует оценка?
  **Ответ:** Из леммы о границе.
- Вопрос 2: Где нужна компактность? Ответ: В последнем переходе.
- Вопрос 3: Проверена ли константа?
  Ответ 3: Да, проверена в ядре.`

func defenseDoc(section, qa string) string {
	var b strings.Builder
	for i, title := range []string{"Задача", "Теорема", "Основная идея", "Доказательство", "Ограничения", "Вопросы и ответы"} {
		fmt.Fprintf(&b, "## %d. %s\n%s\n", i+1, title, section)
		if i == 1 {
			fmt.Fprintf(&b, "Цель `%s`, аудит %s.\n", defenseTarget, defenseSHA[:8])
		}
	}
	return b.String() + qa
}

func TestDefenseInvisibleText(t *testing.T) {
	body := strings.Repeat("я", 40) + strings.Repeat("a", 80)
	for name, text := range map[string]string{
		"zero-width padding":  defenseDoc(strings.Repeat("я", 40)+strings.Repeat("\u200b", 80), questions),
		"non-graphic padding": defenseDoc(strings.Repeat("я", 40)+strings.Repeat("\ue000", 80), questions),
		"split placeholder":   defenseDoc(body, questions+" TO\u200bDO"),
		"invisible answer":    defenseDoc(body, strings.Replace(questions, "Да, проверена в ядре.", "\u200b", 1)),
		"non-graphic answer":  defenseDoc(body, strings.Replace(questions, "Да, проверена в ядре.", "\ue000", 1)),
	} {
		t.Run(name, func(t *testing.T) {
			if ValidateDefenseRU([]byte(text), defenseTarget, defenseSHA) == nil {
				t.Fatal("accepted invisible defense text")
			}
		})
	}
	for _, bad := range []string{"\xff", "\x00", "\v", "\u0085", "\u200b", "\u200c", "\u200d", "\ufeff", "\u00ad", "\u202e", "\u2066"} {
		doc := defenseDoc(body, questions+"<!--"+bad+"-->")
		if ValidateDefenseRU([]byte(doc), defenseTarget, defenseSHA) == nil {
			t.Errorf("accepted hidden invalid character %q", bad)
		}
	}
}

func TestDefenseMarkdown(t *testing.T) {
	doc := defenseDoc(strings.Repeat("я", 120), questions)
	for name, suffix := range map[string]string{
		"TODO in pieces": "TO<!-- -->DO", "TBD in pieces": "T<!-- -->BD", "lorem in pieces": "lorem<!-- --> ipsum",
		"multiline comment": "TO<!--\nignored\n-->DO", "raw placeholder": "<!-- TODO -->",
		"CRLF empty heading": "##\r\n", "CR empty heading": "##\r",
		"inline backticks":   "```foo```\n## Лишний раздел\n```\n```bar```\n```",
		"indented backticks": "    ```\n## Лишний раздел\n    ```",
		"indented tildes":    "    ~~~\n## Лишний раздел\n    ~~~",
		"indented closer":    "```\n    ```", "short closer": "~~~~\n~~~",
		"comment in fence cannot hide heading": "```\n<!--\n```\n## Лишний раздел\n```\n-->\n```",
	} {
		t.Run(name, func(t *testing.T) {
			if ValidateDefenseRU([]byte(doc+"\n"+suffix), defenseTarget, defenseSHA) == nil {
				t.Fatal("accepted malformed Markdown or placeholder")
			}
		})
	}
	for _, prefix := range []string{
		"```foo```", "   ```lean\n<!--\n## Пример\n  ````\t", "~~~a`b\n<!--\n~~~",
		"<!--\n```\n## Скрыто\n-->", "<!-- first -->\t<!-- second -->",
	} {
		if err := ValidateDefenseRU([]byte(prefix+"\n"+doc), defenseTarget, defenseSHA); err != nil {
			t.Errorf("valid prefix %q: %v", prefix, err)
		}
	}
	if err := ValidateDefenseRU([]byte(strings.ReplaceAll(doc, "\n", "\r")), defenseTarget, defenseSHA); err != nil {
		t.Errorf("lone CR: %v", err)
	}
}

func TestDefenseUnansweredReferences(t *testing.T) {
	for _, ref := range []string{"a)", "a.", "о."} {
		last := "- Вопрос 3: Как устроено доказательство (см. п. " + ref + " и b))?"
		qa := questions[:strings.Index(questions, "- Вопрос 3:")] + last
		if ValidateDefenseRU([]byte(defenseDoc(strings.Repeat("я", 120), qa)), defenseTarget, defenseSHA) == nil {
			t.Errorf("counted unanswered question %q", last)
		}
	}
	if n := countQA("В1: Как? О1: Так.\nQ2: Где?\nA2: Здесь.\nВ3: Когда?\nО3: Сейчас."); n != 3 {
		t.Errorf("counted %d explicit answers, want 3", n)
	}
}

func TestDefenseRU(t *testing.T) {
	body := strings.Repeat("я", 40) + strings.Repeat("a", 80)
	doc := defenseDoc(body, questions)
	check := func(doc string) error { return ValidateDefenseRU([]byte(doc), defenseTarget, defenseSHA) }
	for _, good := range []string{doc, strings.ReplaceAll(doc, "\n", "\r\n"), strings.Replace(doc, defenseSHA[:8], defenseSHA, 1),
		defenseDoc(body, "Q1: Как? A1: Так.\nQ2: Зачем? A2: Для оценки.\nQ3: Когда? A3: Всегда."),
		defenseDoc(body, "1. Где? — Здесь.\n2. Как? — Так.\n3. Когда? — Сейчас."),
	} {
		if err := check(good); err != nil {
			t.Errorf("valid defense: %v", err)
		}
	}
	for name, pair := range map[string][2]string{
		"order": {"## 3.", "## 4."}, "H3": {"## 3.", "### 3."}, "English": {"Задача", "Problem"},
		"duplicate": {"## 2.", "## 1."}, "unnumbered": {"## 1.", "##"},
		"119 runes":   {body, body[:len(body)-1] + strings.Repeat(" \t", 40)},
		"39 Cyrillic": {body, "a" + strings.TrimPrefix(body, "я")},
		"hidden body": {body, "<!--" + body + "-->"}, "code": {body, "```\n" + body + "\n```"},
		"wrong target": {defenseTarget, "X" + defenseTarget}, "longer target": {defenseTarget, defenseTarget + ".other"},
		"short hash": {defenseSHA[:8], defenseSHA[:7]}, "wrong extension": {defenseSHA[:8], defenseSHA[:8] + "a"},
		"repeated question": {"Проверена ли константа?", "  КАК следует   оценка?"},
		"unanswered":        {"Ответ 3: Да, проверена в ядре.", "Ответ 3:"}, "wrong number": {"Ответ 3:", "Ответ 1:"},
		"missing last": {questions, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if err := check(strings.Replace(doc, pair[0], pair[1], 1)); err == nil {
				t.Error("accepted invalid defense")
			}
		})
	}
	for _, suffix := range []string{"\n## Приложение", "\n## 7. Ещё", " TBD", " Todo", " fixme", " Lorem   Ipsum", " [Insert here]", "\xff"} {
		if check(doc+suffix) == nil {
			t.Errorf("accepted %q", suffix)
		}
	}
	parts := strings.Split(defenseDoc(body, "Q: А? A: Да.\nQ: Б? A: Да.\nQ: В? A: Да."), body)
	for i := 0; i < 6; i++ {
		bad := strings.Join(parts[:i+1], body) + strings.Join(parts[i+1:], body)
		if check(bad) == nil {
			t.Errorf("unchecked section %d", i+1)
		}
	}
	if ValidateDefenseRU([]byte(doc), "", defenseSHA) == nil || ValidateDefenseRU([]byte(doc), defenseTarget, defenseSHA[:12]) == nil {
		t.Fatal("invalid proof input")
	}
}
