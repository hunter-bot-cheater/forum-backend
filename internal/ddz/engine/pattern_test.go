package engine

import (
	"encoding/json"
	"testing"
)

// hand 把「555666」这种牌面串转成手牌，供表驱动用例直接写直观的输入。
//
// 3~10 写数字或 T，J/Q/K/A 照写，2 写 2，s 是小王、x 是大王。
// 同一个点数出现多次时花色自动轮换，所以四张同点数也能正常构造。
func hand(t *testing.T, spec string) []Card {
	t.Helper()
	used := make(map[int]int, len(spec))
	cards := make([]Card, 0, len(spec))
	for i := 0; i < len(spec); i++ {
		rank := 0
		ch := spec[i]
		switch {
		case ch >= '3' && ch <= '9':
			rank = int(ch - '0')
		case ch == 'T':
			rank = 10
		case ch == 'J':
			rank = 11
		case ch == 'Q':
			rank = 12
		case ch == 'K':
			rank = 13
		case ch == 'A':
			rank = 1
		case ch == '2':
			rank = 2
		case ch == 's':
			rank = 14
		case ch == 'x':
			rank = 15
		default:
			t.Fatalf("手牌串里有不认识的字符 %q（%s）", string(ch), spec)
		}
		suit := Suit(used[rank] % 4)
		if rank > 13 {
			suit = SuitJoker
		}
		used[rank]++
		cards = append(cards, NewCard(rank, suit))
	}
	return cards
}

// TestParseKinds 把 14 种牌型各钉一条，重点在 Main 与 High 的取值口径：
// Main 是顺子的张数、连对的对数、飞机的组数，其它牌型固定为 1；
// High 是主牌里最大的 Value（3 最小、A=12、2=13、王=14/15）。
func TestParseKinds(t *testing.T) {
	cases := []struct {
		name string
		spec string
		kind Kind
		main int
		high int
	}{
		{"单张最小", "3", KindSingle, 1, 1},
		{"单张A", "A", KindSingle, 1, 12},
		{"单张2", "2", KindSingle, 1, 13},
		{"单张大王", "x", KindSingle, 1, 15},
		{"对子", "55", KindPair, 1, 3},
		{"对2", "22", KindPair, 1, 13},
		{"三张", "555", KindTriple, 1, 3},
		{"三带一", "5556", KindTripleWithSingle, 1, 3},
		{"三带二", "55566", KindTripleWithPair, 1, 3},
		{"顺子五张", "34567", KindStraight, 5, 5},
		{"顺子到A", "TJQKA", KindStraight, 5, 12},
		{"连对三对", "334455", KindConsecutivePairs, 3, 3},
		{"连对四对", "33445566", KindConsecutivePairs, 4, 4},
		{"飞机两组", "555666", KindPlane, 2, 4},
		{"飞机三组", "555666777", KindPlane, 3, 5},
		{"飞机带单", "55566678", KindPlaneWithSingles, 2, 4},
		{"飞机带对", "5556667788", KindPlaneWithPairs, 2, 4},
		{"飞机三组带三单", "55566677789T", KindPlaneWithSingles, 3, 5},
		{"飞机三组带三对", "5556667778899TT", KindPlaneWithPairs, 3, 5},
		{"四带二", "555567", KindFourWithTwo, 1, 3},
		{"四带一对", "555566", KindFourWithTwo, 1, 3},
		{"四带两对", "55556677", KindFourWithTwoPairs, 1, 3},
		{"炸弹", "5555", KindBomb, 1, 3},
		{"王炸", "sx", KindRocket, 1, 15},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pattern, ok := Parse(hand(t, c.spec))
			if !ok {
				t.Fatalf("%s 应当判成 %s，实际判成非法", c.spec, c.kind)
			}
			if pattern.Kind != c.kind {
				t.Fatalf("%s 牌型应为 %s，实际 %s", c.spec, c.kind, pattern.Kind)
			}
			if pattern.Main != c.main {
				t.Fatalf("%s 的 Main 应为 %d，实际 %d", c.spec, c.main, pattern.Main)
			}
			if pattern.High != c.high {
				t.Fatalf("%s 的 High 应为 %d，实际 %d", c.spec, c.high, pattern.High)
			}
		})
	}
}

// TestParseInvalid 收集「看起来像但其实不合法」的组合。
// 这些是最容易在玩家手里出现、也最容易被判定写松的地方。
func TestParseInvalid(t *testing.T) {
	specs := []string{
		"",           // 空
		"34",         // 两张不同点数
		"3456",       // 四张顺子：顺子至少五张
		"3344",       // 两对：连对至少三对
		"JQKA2",      // 2 不能接在 A 后面
		"TJQKA2",     // 同上，六张
		"5556667",    // 飞机少一张翅膀
		"55556666",   // 两个炸弹：既不是炸弹也不是四带二
		"5556677",    // 三张三张地凑不上翅膀
		"55556789",   // 四带二只能带两张
		"5555667788", // 四带两对多带了一对
		"AA22",       // 断开的连对
		"5556667789", // 飞机带对张数够了，但 8、9 各一张凑不成对
		"555777",     // 三张不连续，不能当飞机
		"2A345",      // 2 混进顺子
		"5555sx5",    // 五张同点数
	}
	for _, spec := range specs {
		t.Run(spec, func(t *testing.T) {
			if _, ok := Parse(hand(t, spec)); ok {
				t.Fatalf("%q 不该判成合法牌型", spec)
			}
		})
	}
}

// TestParseKeepsInputOrder 确认 Parse 不会就地排序调用方的手牌。
// 传进来的通常是玩家手里的切片，动了它前端就会看到牌序自己跳。
func TestParseKeepsInputOrder(t *testing.T) {
	cards := hand(t, "75436")
	before := make([]Card, len(cards))
	copy(before, cards)

	if _, ok := Parse(cards); !ok {
		t.Fatalf("7 5 4 3 6 排好之后是 34567，应当能判成顺子")
	}
	for i := range cards {
		if cards[i] != before[i] {
			t.Fatalf("Parse 改动了入参顺序：第 %d 张从 %s 变成 %s", i, before[i], cards[i])
		}
	}
}

// TestBeats 覆盖比大小的三条规则：王炸最大、炸弹压非炸弹、
// 其余必须同型同长且点数更大。
func TestBeats(t *testing.T) {
	cases := []struct {
		name   string
		winner string
		loser  string
	}{
		{"同型比点数", "66", "55"},
		{"顺子同长比最大", "45678", "34567"},
		{"连对比最大", "445566", "334455"},
		{"飞机同组比最大", "666777", "555666"},
		{"炸弹压顺子", "3333", "TJQKA"},
		{"大炸弹压小炸弹", "AAAA", "3333"},
		{"王炸压炸弹", "sx", "AAAA"},
		{"王炸压顺子", "sx", "TJQKA"},
		{"四带二压同类", "666678", "555567"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			winner, ok := Parse(hand(t, c.winner))
			if !ok {
				t.Fatalf("%s 应当合法", c.winner)
			}
			loser, ok := Parse(hand(t, c.loser))
			if !ok {
				t.Fatalf("%s 应当合法", c.loser)
			}
			if !winner.Beats(loser) {
				t.Fatalf("%s 应当压过 %s", c.winner, c.loser)
			}
			if loser.Beats(winner) {
				t.Fatalf("%s 不该压过 %s", c.loser, c.winner)
			}
		})
	}
}

// TestBeatsRejects 覆盖压不过的几种情形，尤其是「长度不同」这条：
// 玩家最容易拿六张顺子去压五张顺子。
func TestBeatsRejects(t *testing.T) {
	cases := []struct {
		name string
		play string
		last string
	}{
		{"点相同不算压过", "55", "55"},
		{"点数更小", "44", "55"},
		{"长度不同的顺子", "456789", "34567"},
		{"长度不同的连对", "44556677", "334455"},
		{"飞机组数不同", "666777888", "555666"},
		{"三带一压不了三带二", "5556", "44477"},
		{"单张压不了对子", "x", "22"},
		{"炸弹压不了王炸", "AAAA", "sx"},
		{"四带二压不了炸弹", "555567", "3333"},
		{"飞机带单压不了飞机带对", "55566678", "4445556677"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			play, ok := Parse(hand(t, c.play))
			if !ok {
				t.Fatalf("%s 应当合法", c.play)
			}
			last, ok := Parse(hand(t, c.last))
			if !ok {
				t.Fatalf("%s 应当合法", c.last)
			}
			if play.Beats(last) {
				t.Fatalf("%s 不该压过 %s", c.play, c.last)
			}
		})
	}
}

// TestBeatsInvalid 确认拿零值 Pattern 比大小时不会误判成「能压」。
// 服务端在「这一轮还没人出牌」的位置会拿到零值，判错就等于白送一手。
func TestBeatsInvalid(t *testing.T) {
	pair, ok := Parse(hand(t, "55"))
	if !ok {
		t.Fatalf("55 应当合法")
	}
	if pair.Beats(Pattern{}) {
		t.Fatalf("零值 Pattern 不该被压过的判断放行")
	}
	if (Pattern{}).Beats(pair) {
		t.Fatalf("零值 Pattern 不该压过任何牌")
	}
}

// TestPatternJSONShape 牌型是直接广播给前端的，字段名与 kind 的写法属于协议。
//
// kind 必须是英文码而不是整数：整数等于让前端背一份「4 是三带一」的对照表，
// 将来插一种牌型就全错位。
func TestPatternJSONShape(t *testing.T) {
	pattern, ok := Parse(hand(t, "34567"))
	if !ok {
		t.Fatal("34567 应当是顺子")
	}

	data, err := json.Marshal(pattern)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("反解失败：%v", err)
	}
	if got := decoded["kind"]; got != "straight" {
		t.Fatalf("kind 应当是 straight，实际 %v", got)
	}
	for _, key := range []string{"main", "high", "cards"} {
		if _, exists := decoded[key]; !exists {
			t.Fatalf("缺字段 %s：%s", key, data)
		}
	}

	// 原样送回来要能解成同一个牌型。
	var restored Pattern
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatalf("回解失败：%v", err)
	}
	if restored.Kind != pattern.Kind || restored.Main != pattern.Main || restored.High != pattern.High {
		t.Fatalf("回解之后不一致：%+v vs %+v", restored, pattern)
	}
	if len(restored.Cards) != len(pattern.Cards) {
		t.Fatalf("牌数不一致：%d vs %d", len(restored.Cards), len(pattern.Cards))
	}

	// 不认识的码要报错，不能默默当成无效牌型。
	if err := json.Unmarshal([]byte(`{"kind":"flush"}`), &restored); err == nil {
		t.Fatal("不认识的牌型码应当报错")
	}

	// 零值也要能解：前端拿到 "invalid" 就知道这手不合法。
	invalid := KindInvalid
	if data, err := json.Marshal(invalid); err != nil || string(data) != `"invalid"` {
		t.Fatalf("零值应当序列化成 invalid，实际 %s（%v）", data, err)
	}
}
