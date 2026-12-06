package locales

import "testing"

func TestChineseSource(t *testing.T) {
	zh := In("zh-Hans")
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"Console", zh.Console(), "控制台"},
		{"RunFlow", zh.RunFlow(), "▶  运行流程"},
		{"NoSteps", zh.NoSteps(), "还没有步骤"},
		{"StatusFail", zh.StatusFail(), "失败"},
		{"TabElements", zh.TabElements(), "元素"},
		{"AssertVisible", zh.AssertVisible(), "断言可见"},
		{"StepsSuffix", zh.StepsSuffix(), "步"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}
}

func TestEnglishCatalog(t *testing.T) {
	en := In("en")
	if got := en.Console(); got != "Console" {
		t.Errorf("English Console() = %q", got)
	}
	if got := en.RunFlow(); got != "▶  Run flow" {
		t.Errorf("English RunFlow() = %q", got)
	}
	if got := en.NoSteps(); got != "No steps yet" {
		t.Errorf("English NoSteps() = %q", got)
	}
	if got := en.StepsSuffix(); got != "steps" {
		t.Errorf("English StepsSuffix() = %q", got)
	}
}
