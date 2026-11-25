package engine

import "testing"

// TestCardString 钉住显示文案。服务端日志、回放列表和错误提示都直接用它，
// 拼错的时候现场只有一串「♠?」，排查起来毫无线索。
func TestCardString(t *testing.T) {
	cases := []struct {
		card Card
		want string
	}{
		{NewCard(1, SuitSpade), "♠A"},
		{NewCard(10, SuitHeart), "♥10"},
		{NewCard(13, SuitDiamond), "♦K"},
		{NewCard(2, SuitClub), "♣2"},
		{NewCard(14, SuitJoker), "小王"},
		{NewCard(15, SuitJoker), "大王"},
	}

	for _, c := range cases {
		if got := c.card.String(); got != c.want {
			t.Fatalf("%d 号牌应显示为 %q，实际 %q", c.card.Rank, c.want, got)
		}
	}
}

// TestKindNames 确认每种牌型都有自己的中文名，没有落到兜底分支上。
// 一旦两个常量撞名，前端提示会出现「你出的顺子压不了顺子」这种鬼话。
func TestKindNames(t *testing.T) {
	kinds := []Kind{
		KindSingle,
		KindPair,
		KindTriple,
		KindTripleWithSingle,
		KindTripleWithPair,
		KindStraight,
		KindConsecutivePairs,
		KindPlane,
		KindPlaneWithSingles,
		KindPlaneWithPairs,
		KindFourWithTwo,
		KindFourWithTwoPairs,
		KindBomb,
		KindRocket,
	}

	seen := make(map[string]Kind, len(kinds))
	for _, kind := range kinds {
		name := kind.String()
		if name == "无效牌型" {
			t.Fatalf("%d 号牌型没有中文名", kind)
		}
		if other, ok := seen[name]; ok {
			t.Fatalf("%d 号与 %d 号牌型撞名：%s", other, kind, name)
		}
		seen[name] = kind
	}

	if KindInvalid.String() != "无效牌型" {
		t.Fatalf("零值牌型应显示为「无效牌型」，实际 %q", KindInvalid.String())
	}
	if Kind(99).String() != "无效牌型" {
		t.Fatalf("未知牌型应回落到「无效牌型」，实际 %q", Kind(99).String())
	}
}
