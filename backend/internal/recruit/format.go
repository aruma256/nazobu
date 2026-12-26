package recruit

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Discord のメッセージ本文の上限。
const messageMaxRunes = 2000

func formatCard(message, createdBy string, participants []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "📣 %s\n募集: %s\n\n参加 %d人", message, mention(createdBy), len(participants))
	if len(participants) == 0 {
		return b.String()
	}
	b.WriteString("\n")

	length := utf8.RuneCountInString(b.String())
	for i, subject := range participants {
		part := mention(subject)
		if i > 0 {
			part = " " + part
		}
		length += utf8.RuneCountInString(part)
		if length+utf8.RuneCountInString(omittedSuffix(len(participants)-i-1)) > messageMaxRunes {
			b.WriteString(omittedSuffix(len(participants) - i))
			break
		}
		b.WriteString(part)
	}
	return b.String()
}

func omittedSuffix(count int) string {
	if count == 0 {
		return ""
	}
	return fmt.Sprintf(" ほか%d人", count)
}

func mention(subject string) string {
	return "<@" + subject + ">"
}
