package runner

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
)

// The reviewer and the implementer report in fixed lines that reifu reads
// (spec 022). Only "REIFU_REVIEW: pass" completes a phase.
const (
	reviewVerdictKey      = "REIFU_REVIEW:"
	implementReportKey    = "REIFU_IMPLEMENT:"
	implementIncompleteAt = "incomplete"
	failReasonKey         = "FAIL_REASON:"
	// markerReasonMaxRunes caps the reason taken from the lines before a report line.
	markerReasonMaxRunes = 300

	VerdictPass = "pass"
	VerdictFail = "fail"
	VerdictNone = "none"
)

const reviewVerdictInstruction = `

---

## 判定（reifu が読みます）

返答の最後の行に、次のどちらかを 1 行だけで書いてください。この行がないと、reifu はこのフェーズを完了にしません。

* 指摘をすべて直し、検証が通り、このフェーズを完了にしてよいとき: ` + "`REIFU_REVIEW: pass`" + `
* 直せない問題が残っている、または次のフェーズに進むべきでないとき: 理由を書いたうえで ` + "`REIFU_REVIEW: fail`" + `

フックなどのあとにもう一度返答するときも、最後の行に判定を書き直してください。
`

const reviewReadOnlyInstruction = `

---

## 指摘のみモード（reifu が読みます）

このモードでは以下の指示を優先してください。ファイルの作成・編集・削除は一切行わず、確認と具体的な指摘の出力のみを行ってください（書き込みを伴うフォーマット実行も行わないでください）。修正は担当エージェントが行います。
テストや検証は ` + "`CORE.md`" + `（ない場合は ` + "`AGENTS.md`" + `）のテスト方針に従い、変更範囲の確認に留めて不要な全体テストや重い検査の重複実行を避けてください。

問題がなく完了にしてよい場合は、返答の最後の行に ` + "`REIFU_REVIEW: pass`" + ` と書いてください。
修正が必要な場合は、具体的な指摘・該当箇所・修正方針を書いたうえで、最後の行に ` + "`REIFU_REVIEW: fail`" + ` と書いてください。
`

const implementReportInstruction = `

---

## 実装の報告（reifu が読みます）

このフェーズを最後まで実装できなかったときは、残ったことを書いたうえで、返答の最後の行に ` + "`REIFU_IMPLEMENT: incomplete`" + ` と書いてください。reifu はコミットの前で止めます。
最後まで実装できたときは、返答の最後の行に ` + "`REIFU_IMPLEMENT: complete`" + ` と書いてください。
`

// ReviewFailedError stops a phase whose review did not pass.
type ReviewFailedError struct {
	Verdict, Reason, Report string
}

func (e *ReviewFailedError) Error() string {
	msg := fmt.Sprintf("the review did not pass (verdict: %s)", e.Verdict)
	if e.Verdict == VerdictNone {
		msg += "; the reviewer wrote no REIFU_REVIEW line"
	}
	if e.Reason != "" {
		msg += ": " + e.Reason
	}
	return msg + "; see " + e.Report
}

// ShortError omits the excerpted reviewer body while preserving verdict and report path.
func (e *ReviewFailedError) ShortError() string {
	msg := fmt.Sprintf("the review did not pass (verdict: %s)", e.Verdict)
	if e.Verdict == VerdictNone {
		msg += "; the reviewer wrote no REIFU_REVIEW line"
	}
	return msg + "; see " + e.Report
}

// ImplementIncompleteError stops a phase whose implementer reported it unfinished.
type ImplementIncompleteError struct {
	Reason, Log string
}

func (e *ImplementIncompleteError) Error() string {
	msg := "the implementer reported the phase incomplete (REIFU_IMPLEMENT: incomplete)"
	if e.Reason != "" {
		msg += ": " + e.Reason
	}
	return msg + "; see " + e.Log
}

// ShortError omits the excerpted implementer response while preserving the log path.
func (e *ImplementIncompleteError) ShortError() string {
	return "the implementer reported the phase incomplete (REIFU_IMPLEMENT: incomplete); see " + e.Log
}

// markerValue returns the value after key when line is a report line. Quotes,
// list marks and emphasis around the line are ignored.
func markerValue(line, key string) (string, bool) {
	line = strings.Trim(strings.TrimSpace(line), ">*`_- \t")
	if len(line) < len(key) || !strings.EqualFold(line[:len(key)], key) {
		return "", false
	}
	return strings.ToLower(strings.Trim(strings.TrimSpace(line[len(key):]), "*`_ \t.")), true
}

// lastMarker returns the value of the last report line with key and up to
// three non-empty lines before it as the reason.
func lastMarker(output, key string) (value, reason string, found bool) {
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	at := -1
	for i, line := range lines {
		if v, ok := markerValue(line, key); ok {
			value, at, found = v, i, true
		}
	}
	if !found {
		return "", "", false
	}
	var before []string
	for i := at - 1; i >= 0 && len(before) < 3; i-- {
		if text := strings.TrimSpace(lines[i]); text != "" {
			before = append([]string{text}, before...)
		}
	}
	reason = strings.Join(before, " / ")
	if r := []rune(reason); len(r) > markerReasonMaxRunes {
		reason = string(r[:markerReasonMaxRunes]) + "…"
	}
	return value, reason, true
}

func parseReviewVerdict(output string) (verdict, reason string) {
	value, reason, found := lastMarker(output, reviewVerdictKey)
	switch {
	case !found:
		return VerdictNone, ""
	case value == VerdictPass:
		return VerdictPass, ""
	case value == VerdictFail:
		return VerdictFail, reason
	default:
		return VerdictNone, reason
	}
}

func reportsIncomplete(output string) (bool, string) {
	value, reason, found := lastMarker(output, implementReportKey)
	return found && value == implementIncompleteAt, reason
}

// parseFailReason extracts the last "FAIL_REASON: ..." line from agent output,
// preserving original casing while trimming surrounding Markdown decoration.
func parseFailReason(output string) (string, bool) {
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	var reason string
	found := false
	for _, raw := range lines {
		line := strings.Trim(strings.TrimSpace(raw), ">*`_- \t")
		if len(line) < len(failReasonKey) || !strings.EqualFold(line[:len(failReasonKey)], failReasonKey) {
			continue
		}
		val := strings.Trim(strings.TrimSpace(line[len(failReasonKey):]), "`*")
		if val == "" {
			continue
		}
		if r := []rune(val); len(r) > 300 {
			val = string(r[:300]) + "…"
		}
		reason, found = val, true
	}
	return reason, found
}

// outputCapture keeps the agent's readable output for the report lines.
type outputCapture struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (c *outputCapture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Write(p)
}

func (c *outputCapture) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}
