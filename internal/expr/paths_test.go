package expr

import (
	"fmt"
	"testing"
)

func TestMemberPaths(t *testing.T) {
	tpl, err := Compile(`{{ results.period.output.from }} {{ results["b"].output?.x + len(results[k.name]) }} {{ results.c.output[0].y }} {{ results.period.output.from }}`, []string{"results", "k"})
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(tpl.MemberPaths("results"))
	want := "[[period] [period output] [period output from] [b] [b output] [b output x] [c] [c output]]"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if p := tpl.MemberPaths("other"); p != nil {
		t.Errorf("other: %v", p)
	}
}
