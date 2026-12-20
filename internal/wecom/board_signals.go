package wecom

import (
	"regexp"
	"strings"
)

// Factory's section boundary is a signed, dated heading, not any Markdown
// subheading. Do not treat an owner's text, plan, example or older finding as
// the current result. Emit constants only, never the text matched on a card.
var (
	boardHeading     = regexp.MustCompile(`^## (.+?) · (?:(plan|question|review) · )?[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}$`)
	boardFixRound    = regexp.MustCompile(`\A---\r?\n(?:[a-z]+:[^\r\n]*\r?\n)*?round: [ \t]*(?:[2-9]|[1-9][0-9]+)[ \t]*\r?\n(?:[a-z]+:[^\r\n]*\r?\n)*?---\r?\n`)
	boardTestFailure = regexp.MustCompile(`^(?:(?:built,? )?tests?(?: results?)?[: ]+?(?:are |is )?(?:still )?fail(?:s|ed|ing|ure|ures)?|pushed with (?:a )?failing tests?|failing tests? on base)\b`)
	boardFailure     = regexp.MustCompile(`^(?:factory )?(build|review|ship|run|push|merge|install|release)(?: run)? (?:still )?(?:fail(?:s|ed|ing)?|stopped|refused|rejected)\b`)
	boardBlock       = regexp.MustCompile(`^(?:(?:(?:build|review|ship|run|currently|still|status:) )?(?:blocked|blocker|cannot (?:build|be built|proceed|ship|merge)|unable to (?:build|ship|merge)|needs? (?:approval|input)|awaiting (?:approval|input|owner)|waiting for (?:owner|approval)|merge conflict not resolved|unresolved (?:merge )?conflicts?|the merge conflicted|install needs sudo)|conflicts with .+ could not resolve)\b`)
)

func latestBoardSection(body string) string {
	start := -1
	for offset := 0; offset < len(body); {
		line, _, _ := strings.Cut(body[offset:], "\n")
		if strings.HasPrefix(line, "## ") && boardHeading.MatchString(strings.TrimSpace(line)) {
			start = offset
		}
		offset += len(line) + 1
	}
	if start < 0 {
		return ""
	}
	return strings.TrimSpace(body[start:])
}

func boardSignal(data string) string {
	section := latestBoardSection(data)
	heading, body, _ := strings.Cut(section, "\n")
	m := boardHeading.FindStringSubmatch(strings.TrimSpace(heading))
	if m == nil || m[1] != "factory" || m[2] == "plan" {
		return ""
	}
	if m[2] == "question" {
		return "waiting for input"
	}
	var verdict, problem, fence string
	for raw := range strings.SplitSeq(body, "\n") {
		line := strings.TrimSpace(raw)
		if fence != "" {
			if strings.HasPrefix(line, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fence = line[:3]
			continue
		}
		if line == "" || len(line) > 4096 || strings.HasPrefix(line, ">") {
			continue
		}
		line = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "- "), "* ")))
		line = strings.ReplaceAll(strings.ReplaceAll(line, "**", ""), "`", "")
		if m[2] == "review" {
			switch line {
			case "verdict: pass":
				verdict = "review passed"
			case "verdict: fix":
				verdict = "review requested fixes"
			}
		}
		switch {
		case boardTestFailure.MatchString(line):
			return "tests failed"
		case strings.HasPrefix(line, "not shipped:"):
			problem = "ship blocked"
		case strings.HasPrefix(line, "waiting for input"):
			problem = "waiting for input"
		case boardBlock.MatchString(line):
			problem = "blocked"
		default:
			if failed := boardFailure.FindStringSubmatch(line); failed != nil {
				problem = failed[1] + " failed"
			}
		}
	}
	if problem != "" {
		return problem
	}
	return verdict
}
