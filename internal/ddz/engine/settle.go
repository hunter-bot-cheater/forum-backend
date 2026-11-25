package engine

import "fmt"

// Settlement 是一局结束后的算分结果，字段都带 json tag，可直接塞进推送帧。
//
// 口径取通行的叫分制：底分是地主叫出来的分，倍数 = 2^炸弹数，
// 春天或反春天再翻一倍。地主按农民人数收份、也按人数赔份，
// 所以任何人数下 Changes 加起来都是 0（2 人局地主只算一份）。
type Settlement struct {
	// Landlord 是地主座位。
	Landlord int `json:"landlord"`
	// Winner 是先出完手牌的座位。
	Winner int `json:"winner"`
	// LandlordWin 表示地主这边赢了。
	LandlordWin bool `json:"landlord_win"`
	// Base 是地主叫出的底分。
	Base int `json:"base"`
	// Bombs 是这一局出过的炸弹数，王炸也算一个。
	Bombs int `json:"bombs"`
	// Spring 表示春天：地主赢且农民一手都没出过。
	Spring bool `json:"spring"`
	// AntiSpring 表示反春天：农民赢且地主只出过第一手。
	AntiSpring bool `json:"anti_spring"`
	// Multiplier 是倍数，含炸弹与春天。
	Multiplier int `json:"multiplier"`
	// Unit 是每个农民的一份得失，地主的份数是它乘以农民人数。
	Unit int `json:"unit"`
	// Changes 是每家的得失，正为赢、负为输。
	Changes []int `json:"changes"`
}

// Settle 从已经结束的出牌状态算分。base 是地主叫出的底分，必须为正。
//
// 春天与反春天按通行定义判：地主赢时看农民有没有出过牌，
// 农民赢时看地主是不是只出了开局那一手。两者只在对应阵营赢的时候成立。
func Settle(t *Trick, landlord, base int) (*Settlement, error) {
	if !t.Over() {
		return nil, fmt.Errorf("engine: 这局还没结束，不能结算")
	}
	if landlord < 0 || landlord >= t.seats {
		return nil, fmt.Errorf("engine: 地主座位 %d 越界（共 %d 人）", landlord, t.seats)
	}
	if base < 1 {
		return nil, fmt.Errorf("engine: 底分必须大于 0，收到 %d", base)
	}

	winner, _ := t.Winner()
	landlordWin := winner == landlord

	// 春天：地主赢，且每个农民一手都没出过。
	// 反春天：农民赢，且地主只出了开局第一手，之后再没压过牌。
	spring := false
	antiSpring := false
	if landlordWin {
		spring = true
		for seat := 0; seat < t.seats; seat++ {
			if seat == landlord {
				continue
			}
			if t.Plays(seat) > 0 {
				spring = false
				break
			}
		}
	} else if t.Plays(landlord) == 1 {
		antiSpring = true
	}

	// 一副牌最多 13 个四张炸弹加一个王炸，1<<14 远在 int 范围内。
	multiplier := 1 << t.Bombs()
	if spring || antiSpring {
		multiplier *= 2
	}
	unit := base * multiplier

	// 先按地主赢算，输的时候整体取反，两种结果共用一套份数规则。
	changes := make([]int, t.seats)
	for seat := 0; seat < t.seats; seat++ {
		if seat == landlord {
			changes[seat] = (t.seats - 1) * unit
		} else {
			changes[seat] = -unit
		}
	}
	if !landlordWin {
		for seat := 0; seat < t.seats; seat++ {
			changes[seat] = -changes[seat]
		}
	}

	return &Settlement{
		Landlord:    landlord,
		Winner:      winner,
		LandlordWin: landlordWin,
		Base:        base,
		Bombs:       t.Bombs(),
		Spring:      spring,
		AntiSpring:  antiSpring,
		Multiplier:  multiplier,
		Unit:        unit,
		Changes:     changes,
	}, nil
}
