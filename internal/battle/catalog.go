package battle

// SpiritSpec defines one playable Daoist gourd spirit aligned with huluqiankun-art.
type SpiritSpec struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Role           string `json:"role"` // dps, aoe, tank, healer
	MaxHP          int    `json:"maxHp"`
	ATK            int    `json:"atk"`
	DEF            int    `json:"def"`
	SPD            int    `json:"spd"`
	BasicName      string `json:"basicName"`
	BasicFx        string `json:"basicFx"`
	Skill1Name     string `json:"skill1Name"`
	Skill1Fx       string `json:"skill1Fx"`
	Skill1Cost     int    `json:"skill1Cost"`
	Skill2Name     string `json:"skill2Name"`
	Skill2Fx       string `json:"skill2Fx"`
	Skill2Cost     int    `json:"skill2Cost"`
	HasGuardAction bool   `json:"hasGuardAction"`
}

// RegionSpec defines one of the 6 launch battle zones matching scene-placements.json.
type RegionSpec struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	PlateKey       string       `json:"plateKey"`
	DifficultyMult float64      `json:"difficultyMult"`
	HeroSlots      [][2]float64 `json:"heroSlots"`
	EnemySlots     [][2]float64 `json:"enemySlots"`
	BossSlot       [2]float64   `json:"bossSlot"`
}

// CurioSpec defines a between-wave co-op gourd blessing choice.
type CurioSpec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Kind        string `json:"kind"` // atk_pct, spd_pct, wave_shield, heal_pct, resonance_pct, shards_pct
	Value       int    `json:"value"`
}

// AffixSpec defines a host-selectable realm affix (never paywalled).
type AffixSpec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	RewardPct   int    `json:"rewardPct"`
}

var SpiritCatalog = []SpiritSpec{
	{
		ID: "char_001", Name: "葫小满", Role: "dps",
		MaxHP: 1280, ATK: 172, DEF: 92, SPD: 108,
		BasicName: "青葫灵击", BasicFx: "attack-contact",
		Skill1Name: "青玉剑诀", Skill1Fx: "jade-slash", Skill1Cost: 2,
		Skill2Name: "乾坤葫阵", Skill2Fx: "fx_001_summon", Skill2Cost: 3,
		HasGuardAction: true,
	},
	{
		ID: "char_002", Name: "桃枝", Role: "aoe",
		MaxHP: 1180, ATK: 162, DEF: 86, SPD: 114,
		BasicName: "桃木点枝", BasicFx: "attack-contact",
		Skill1Name: "桃华绽放", Skill1Fx: "peach-bloom", Skill1Cost: 2,
		Skill2Name: "春风净邪", Skill2Fx: "lotus-cleanse", Skill2Cost: 3,
	},
	{
		ID: "char_003", Name: "砚山", Role: "tank",
		MaxHP: 1560, ATK: 132, DEF: 138, SPD: 96,
		BasicName: "玄砚重击", BasicFx: "attack-contact",
		Skill1Name: "玄砚镇岳", Skill1Fx: "inkstone-pulse", Skill1Cost: 2,
		Skill2Name: "青玉护佑", Skill2Fx: "jade-shield", Skill2Cost: 2,
		HasGuardAction: true,
	},
	{
		ID: "char_004", Name: "铃溪", Role: "healer",
		MaxHP: 1220, ATK: 138, DEF: 98, SPD: 110,
		BasicName: "清铃水波", BasicFx: "bell-water",
		Skill1Name: "灵泉回春", Skill1Fx: "healing-pulse", Skill1Cost: 2,
		Skill2Name: "净莲祈福", Skill2Fx: "lotus-cleanse", Skill2Cost: 3,
	},
}

var RegionCatalog = []RegionSpec{
	{
		ID: "huliyun", Name: "葫云观", PlateKey: "delivery/scenes/bg-battle-huliyun.png", DifficultyMult: 1.0,
		HeroSlots:  [][2]float64{{0.24, 0.74}, {0.32, 0.66}, {0.38, 0.80}, {0.18, 0.68}},
		EnemySlots: [][2]float64{{0.64, 0.80}, {0.72, 0.66}, {0.79, 0.75}},
		BossSlot:   [2]float64{0.72, 0.74},
	},
	{
		ID: "taoxi", Name: "桃溪桥畔", PlateKey: "delivery/scenes/bg-battle-peach.png", DifficultyMult: 1.08,
		HeroSlots:  [][2]float64{{0.22, 0.75}, {0.30, 0.67}, {0.36, 0.80}, {0.17, 0.69}},
		EnemySlots: [][2]float64{{0.64, 0.79}, {0.72, 0.67}, {0.80, 0.75}},
		BossSlot:   [2]float64{0.72, 0.73},
	},
	{
		ID: "qinghuang", Name: "青篁石庭", PlateKey: "delivery/scenes/bg-battle-qinghuang.png", DifficultyMult: 1.15,
		HeroSlots:  [][2]float64{{0.24, 0.74}, {0.32, 0.66}, {0.38, 0.80}, {0.18, 0.68}},
		EnemySlots: [][2]float64{{0.64, 0.80}, {0.72, 0.66}, {0.79, 0.75}},
		BossSlot:   [2]float64{0.72, 0.74},
	},
	{
		ID: "mozhao", Name: "墨沼石台", PlateKey: "delivery/scenes/bg-battle-inkmarsh.png", DifficultyMult: 1.24,
		HeroSlots:  [][2]float64{{0.23, 0.75}, {0.31, 0.67}, {0.37, 0.80}, {0.18, 0.69}},
		EnemySlots: [][2]float64{{0.64, 0.80}, {0.72, 0.66}, {0.80, 0.75}},
		BossSlot:   [2]float64{0.72, 0.74},
	},
	{
		ID: "yuelian", Name: "月莲池", PlateKey: "delivery/scenes/bg-battle-moonlotus.png", DifficultyMult: 1.32,
		HeroSlots:  [][2]float64{{0.24, 0.74}, {0.32, 0.66}, {0.38, 0.80}, {0.18, 0.68}},
		EnemySlots: [][2]float64{{0.64, 0.80}, {0.72, 0.66}, {0.79, 0.75}},
		BossSlot:   [2]float64{0.72, 0.74},
	},
	{
		ID: "yunfeng", Name: "云峰灵台", PlateKey: "delivery/scenes/bg-battle-yunfeng.png", DifficultyMult: 1.42,
		HeroSlots:  [][2]float64{{0.24, 0.74}, {0.32, 0.66}, {0.38, 0.80}, {0.18, 0.68}},
		EnemySlots: [][2]float64{{0.64, 0.80}, {0.72, 0.66}, {0.79, 0.75}},
		BossSlot:   [2]float64{0.72, 0.74},
	},
}

var CurioCatalog = []CurioSpec{
	{ID: "jade_edge", Name: "青玉锋芒", Description: "全队攻击力 +18%", Kind: "atk_pct", Value: 18},
	{ID: "peach_breeze", Name: "桃溪疾风", Description: "全队行动速度 +15%", Kind: "spd_pct", Value: 15},
	{ID: "inkstone_bastion", Name: "玄砚壁垒", Description: "每波开场全队获得 240 护盾", Kind: "wave_shield", Value: 240},
	{ID: "lotus_spring", Name: "月莲甘露", Description: "立刻回复 30% 气血并提升治疗效果 +25%", Kind: "heal_pct", Value: 25},
	{ID: "gourd_harmony", Name: "乾坤同鸣", Description: "全队共鸣充能效率 +35%", Kind: "resonance_pct", Value: 35},
	{ID: "fortune_coin", Name: "招财福印", Description: "本局结算灵粹收益 +25%（零数值碾压）", Kind: "shards_pct", Value: 25},
}

var AffixCatalog = []AffixSpec{
	{ID: "swift_tide", Name: "灵流急涌", Description: "敌我行动条推进 +20%，结算奖励 +15%", RewardPct: 15},
	{ID: "twin_boss", Name: "双煞并降", Description: "首领波次降临双墨沼魁，结算奖励 +30%", RewardPct: 30},
	{ID: "endless", Name: "无尽试炼", Description: "通关 3 波后可继续无尽挑战，随时撤离保留全部收益", RewardPct: 20},
}

func FindSpirit(id string) SpiritSpec {
	for _, s := range SpiritCatalog {
		if s.ID == id {
			return s
		}
	}
	return SpiritCatalog[0]
}

func FindRegion(id string) RegionSpec {
	for _, r := range RegionCatalog {
		if r.ID == id {
			return r
		}
	}
	return RegionCatalog[0]
}

func HasAffix(affixes []string, target string) bool {
	for _, a := range affixes {
		if a == target {
			return true
		}
	}
	return false
}
