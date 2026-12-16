package wecom

import "strings"

// Syntax selects a less privileged route only. It never grants an action.
func statusQuestion(text string) bool {
	s := strings.Trim(strings.ToLower(strings.TrimSpace(text)), " ?？!！。")
	switch s {
	case "how is it coming along", "how is that going", "how’s that going", "are you still working", "any progress",
		"how is the monitor doing", "how’s it going", "is it still running", "what is the status", "any news",
		"how is the task going", "what’s the status", "monitor status", "task status", "进展如何",
		"进度怎么样了", "现在进度如何", "监控怎么样了", "有结果了吗", "还在跑吗",
		"处理得怎么样了", "status", "progress", "any update", "any updates",
		"what's the status", "how is it going", "how's it going", "still running", "is it done",
		"进度", "状态", "怎么样了", "好了没", "好了吗",
		"现在怎么样了", "有进展吗", "还在监控吗", "进度如何", "现在什么情况":
		return true
	}
	return false
}

func chatQuestion(text string) bool {
	s := strings.ToLower(strings.TrimSpace(text))
	for _, prefix := range []string{"what ", "who ", "why ", "how ", "when ", "where ", "explain ", "tell me ", "translate ", "hello", "你好", "请问", "什么是", "解释", "翻译", "讲个", "写一首"} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return s == "hi" || strings.HasSuffix(s, "?") || strings.HasSuffix(s, "？") || strings.HasSuffix(s, "吗")
}

func monitorRequest(text string) bool {
	s := strings.ToLower(text)
	for _, word := range []string{"monitor", "watch ", "wait for", "keep checking", "监控", "盯着", "持续检查"} {
		if strings.Contains(s, word) {
			return true
		}
	}
	return false
}
