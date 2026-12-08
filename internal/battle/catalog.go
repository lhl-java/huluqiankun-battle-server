package battle

import "time"

// SpiritSkillSpec defines a concrete active/basic skill for a Daoist gourd spirit.
type SpiritSkillSpec struct {
	ID           string `json:"id"`
	Slot         string `json:"slot"`         // basic, skill1, skill2, skill3
	Name         string `json:"name"`
	Cost         int    `json:"cost"`
	FxID         string `json:"fxId"`
	TargetPolicy string `json:"targetPolicy"` // selected, lowest_hp_enemy, highest_shield_enemy, highest_atk_enemy, lowest_hp_ally, all_enemies, all_allies, self
	Description  string `json:"description"`
}

// SpiritSpec defines one playable Daoist gourd spirit aligned with huluqiankun-art.
type SpiritSpec struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Role            string            `json:"role"` // dps, aoe, tank, healer
	MaxHP           int               `json:"maxHp"`
	ATK             int               `json:"atk"`
	DEF             int               `json:"def"`
	SPD             int               `json:"spd"`
	BasicName       string            `json:"basicName"`
	BasicFx         string            `json:"basicFx"`
	Skill1Name      string            `json:"skill1Name"`
	Skill1Fx        string            `json:"skill1Fx"`
	Skill1Cost      int               `json:"skill1Cost"`
	Skill2Name      string            `json:"skill2Name"`
	Skill2Fx        string            `json:"skill2Fx"`
	Skill2Cost      int               `json:"skill2Cost"`
	Skill3Name      string            `json:"skill3Name"`
	Skill3Fx        string            `json:"skill3Fx"`
	Skill3Cost      int               `json:"skill3Cost"`
	HasGuardAction  bool              `json:"hasGuardAction"`
	DefaultOpening  string            `json:"defaultOpening"`
	DefaultPassive1 string            `json:"defaultPassive1"`
	DefaultPassive2 string            `json:"defaultPassive2"`
	Skills          []SpiritSkillSpec `json:"skills"`
}

// OpeningSkillSpec defines a 100% free opening tactic triggered on battle/wave start (borrowed from xuanming Expansion D).
type OpeningSkillSpec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	FxID        string `json:"fxId"`
	Description string `json:"description"`
	CombatBonus int    `json:"combatBonus"` // Always 0: free tactical choice, never monetized
}

// PassiveSpec defines a 100% free tactical passive with exclusive_group mutual exclusion.
// Obeys xuanming's 4 forbidden infinite-scaling rules (never stacks SPD, control hit, team DR, or team auto-heal).
type PassiveSpec struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	ExclusiveGroup string `json:"exclusiveGroup"` // offense, defense, support, pursuit
	Category       string `json:"category"`       // growing, reactive, pursuit
	Description    string `json:"description"`
	CombatBonus    int    `json:"combatBonus"` // Always 0: never monetized
}

// FormationSpec defines one of 5 free Daoist pre-battle team formations.
type FormationSpec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Element     string `json:"element"` // metal, wood, water, fire, earth
	Description string `json:"description"`
}

// WeeklyWuXingSpec defines a deterministic weekly WuXing trial rotation
// strictly paired with 1 build-enabling incentive + 1 gentle counterplay challenge.
type WeeklyWuXingSpec struct {
	ID            string `json:"id"`
	Element       string `json:"element"` // metal, wood, water, fire, earth
	Name          string `json:"name"`
	IncentiveDesc string `json:"incentiveDesc"`
	ChallengeDesc string `json:"challengeDesc"`
	BonusCoinsPct int    `json:"bonusCoinsPct"`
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
	School      string `json:"school"` // sword_break, bastion_counter, harmony_surge
	Description string `json:"description"`
	Kind        string `json:"kind"` // break_tide, vuln_detonate, break_pct, vuln_bonus, shield_blade, guard_counter_burst, heal_wrath, wave_shield, revive_resonance, orb_echo, resonance_twin, resonance_pct
	Value       int    `json:"value"`
}

// CurioSchoolSpec defines a qualitative team resonance unlocked when >=2 curios share a school.
type CurioSchoolSpec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Threshold   int    `json:"threshold"`
	Description string `json:"description"`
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
		Skill3Name: "玄镜破甲斩", Skill3Fx: "sigil-strengthen", Skill3Cost: 3,
		HasGuardAction:  true,
		DefaultOpening:  "open_gourd_omen",
		DefaultPassive1: "pas_break_edge",
		DefaultPassive2: "pas_pursuit_vulnerable",
		Skills: []SpiritSkillSpec{
			{ID: "char_001_basic", Slot: "basic", Name: "青葫灵击", Cost: 0, FxID: "attack-contact", TargetPolicy: "selected", Description: "单体灵击并回 1 灵火；若目标已有破绽，额外接力 +1 层破绽"},
			{ID: "char_001_s1", Slot: "skill1", Name: "青玉剑诀", Cost: 2, FxID: "jade-slash", TargetPolicy: "lowest_hp_enemy", Description: "高伤单体剑诀并施加 2 层【破绽】（全队可共同叠层）"},
			{ID: "char_001_s2", Slot: "skill2", Name: "乾坤葫阵", Cost: 3, FxID: "fx_001_summon", TargetPolicy: "all_enemies", Description: "全体阵法打击；引爆 2 层以上破绽时触发额外穿防暴击"},
			{ID: "char_001_s3", Slot: "skill3", Name: "玄镜破甲斩", Cost: 3, FxID: "sigil-strengthen", TargetPolicy: "highest_shield_enemy", Description: "定向斩击护盾/蓄力目标，对护盾造成 2.4 倍破坏并打断首领明牌蓄力"},
		},
	},
	{
		ID: "char_002", Name: "桃枝", Role: "aoe",
		MaxHP: 1180, ATK: 162, DEF: 86, SPD: 114,
		BasicName: "桃木点枝", BasicFx: "attack-contact",
		Skill1Name: "桃华绽放", Skill1Fx: "peach-bloom", Skill1Cost: 2,
		Skill2Name: "春风净邪", Skill2Fx: "lotus-cleanse", Skill2Cost: 3,
		Skill3Name: "花影迷踪步", Skill3Fx: "growth-level-up", Skill3Cost: 2,
		DefaultOpening:  "open_spring_blossom",
		DefaultPassive1: "pas_breaker_wrath",
		DefaultPassive2: "pas_pursuit_break",
		Skills: []SpiritSkillSpec{
			{ID: "char_002_basic", Slot: "basic", Name: "桃木点枝", Cost: 0, FxID: "attack-contact", TargetPolicy: "selected", Description: "单体打击并溅射血量最低的副目标，回复 1 灵火"},
			{ID: "char_002_s1", Slot: "skill1", Name: "桃华绽放", Cost: 2, FxID: "peach-bloom", TargetPolicy: "all_enemies", Description: "全体花刃齐发，为所有敌人铺挂 1 层【破绽】"},
			{ID: "char_002_s2", Slot: "skill2", Name: "春风净邪", Cost: 3, FxID: "lotus-cleanse", TargetPolicy: "all_allies", Description: "全队驱散负面/禁锢 + 回复气血 + 行动条推进 +180"},
			{ID: "char_002_s3", Slot: "skill3", Name: "花影迷踪步", Cost: 2, FxID: "growth-level-up", TargetPolicy: "highest_atk_enemy", Description: "锁敌最高攻敌人施加 2 回合【蚀劲（攻-18%）】，并拉条自身与残血队友 +220"},
		},
	},
	{
		ID: "char_003", Name: "砚山", Role: "tank",
		MaxHP: 1560, ATK: 132, DEF: 138, SPD: 96,
		BasicName: "玄砚重击", BasicFx: "attack-contact",
		Skill1Name: "玄砚镇岳", Skill1Fx: "inkstone-pulse", Skill1Cost: 2,
		Skill2Name: "青玉护佑", Skill2Fx: "jade-shield", Skill2Cost: 2,
		Skill3Name: "山岳反震壁", Skill3Fx: "growth-rank-up", Skill3Cost: 3,
		HasGuardAction:  true,
		DefaultOpening:  "open_qingxin_barrier",
		DefaultPassive1: "pas_iron_counter",
		DefaultPassive2: "pas_pursuit_break",
		Skills: []SpiritSkillSpec{
			{ID: "char_003_basic", Slot: "basic", Name: "玄砚重击", Cost: 0, FxID: "attack-contact", TargetPolicy: "selected", Description: "稳重敲击并为自身附加防御护盾，回复 1 灵火"},
			{ID: "char_003_s1", Slot: "skill1", Name: "玄砚镇岳", Cost: 2, FxID: "inkstone-pulse", TargetPolicy: "highest_atk_enemy", Description: "重击并嘲讽 2 回合；命中蓄力首领可压制其 30% 蓄力威力"},
			{ID: "char_003_s2", Slot: "skill2", Name: "青玉护佑", Cost: 2, FxID: "jade-shield", TargetPolicy: "all_allies", Description: "全队获得厚重护盾与 1 层【稳心（免疫下一次禁锢）】"},
			{ID: "char_003_s3", Slot: "skill3", Name: "山岳反震壁", Cost: 3, FxID: "growth-rank-up", TargetPolicy: "self", Description: "开启 2 回合反震壁垒 + 嘲讽 + 高额护盾，受击自动反震敌方并回共鸣"},
		},
	},
	{
		ID: "char_004", Name: "铃溪", Role: "healer",
		MaxHP: 1220, ATK: 138, DEF: 98, SPD: 110,
		BasicName: "清铃水波", BasicFx: "bell-water",
		Skill1Name: "灵泉回春", Skill1Fx: "healing-pulse", Skill1Cost: 2,
		Skill2Name: "净莲祈福", Skill2Fx: "lotus-cleanse", Skill2Cost: 3,
		Skill3Name: "生生不息印", Skill3Fx: "growth-awakening", Skill3Cost: 3,
		DefaultOpening:  "open_qingxin_barrier",
		DefaultPassive1: "pas_healing_shield",
		DefaultPassive2: "pas_guard_resonance",
		Skills: []SpiritSkillSpec{
			{ID: "char_004_basic", Slot: "basic", Name: "清铃水波", Cost: 0, FxID: "bell-water", TargetPolicy: "selected", Description: "水波攻击并顺带治愈血量比例最低队友，回复 1 灵火"},
			{ID: "char_004_s1", Slot: "skill1", Name: "灵泉回春", Cost: 2, FxID: "healing-pulse", TargetPolicy: "all_allies", Description: "全队大治疗，对半血以下危急队友触发 1.35 倍急救加成"},
			{ID: "char_004_s2", Slot: "skill2", Name: "净莲祈福", Cost: 3, FxID: "lotus-cleanse", TargetPolicy: "all_allies", Description: "全队净化减益与禁锢 + 气血回复 + 行动条推进 +150"},
			{ID: "char_004_s3", Slot: "skill3", Name: "生生不息印", Cost: 3, FxID: "growth-awakening", TargetPolicy: "lowest_hp_ally", Description: "赐予危急队友【回生印】与护盾：受致命伤时免死并回复 35% 气血"},
		},
	},
}

var OpeningSkillCatalog = []OpeningSkillSpec{
	{
		ID: "open_qingxin_barrier", Name: "清心玄罩", FxID: "jade-shield",
		Description: "每波开场赋予全队 1 层控制免疫与 160 护盾（全免费）",
	},
	{
		ID: "open_gourd_omen", Name: "青葫先机", FxID: "sigil-strengthen",
		Description: "每波开场为敌方主目标预挂 1 层【破绽】并额外获得 +1 灵火（全免费）",
	},
	{
		ID: "open_spring_blossom", Name: "春风拂阵", FxID: "peach-bloom",
		Description: "每波开场全队行动条推进 +150 抢占先手（全免费）",
	},
	{
		ID: "open_mirror_copy", Name: "玄镜映法", FxID: "growth-awakening",
		Description: "每波开场自身首回合技能灵火消耗 -1，且团队共鸣 +16（全免费）",
	},
}

var PassiveCatalog = []PassiveSpec{
	{
		ID: "pas_break_edge", Name: "连击破绽", ExclusiveGroup: "offense", Category: "growing",
		Description: "主动命中叠 1 层【穿防蓄势】（每回合限 +1 层，上限 5 层，每层穿防 +5%）",
	},
	{
		ID: "pas_breaker_wrath", Name: "破盾裂甲", ExclusiveGroup: "offense", Category: "reactive",
		Description: "攻击带护盾或明牌蓄力的敌人时，伤害额外 +24%",
	},
	{
		ID: "pas_iron_counter", Name: "受击蓄势", ExclusiveGroup: "defense", Category: "growing",
		Description: "受击叠 1 层【铁意】（每回合限 +1 层，上限 5 层，每层使护盾与反击 +12%）",
	},
	{
		ID: "pas_guard_resonance", Name: "化劲归元", ExclusiveGroup: "defense", Category: "reactive",
		Description: "【守势】或反震壁抵挡敌方攻击时，全队回复 +1 灵火与 +14 乾坤共鸣",
	},
	{
		ID: "pas_healing_shield", Name: "疗盾厚泽", ExclusiveGroup: "support", Category: "reactive",
		Description: "溢出治疗的 50% 自动转化为护盾（每次行动限触发 1 次）",
	},
	{
		ID: "pas_cleanse_haste", Name: "净灵流风", ExclusiveGroup: "support", Category: "reactive",
		Description: "每次成功驱散负面/禁锢状态，额外回复 8% 气血并增涨 +10 共鸣",
	},
	{
		ID: "pas_pursuit_vulnerable", Name: "破绽追击印", ExclusiveGroup: "pursuit", Category: "pursuit",
		Description: "每回合限 1 次：队友将敌人破绽叠至 >=3 层时，自动追击一次青玉飞剑",
	},
	{
		ID: "pas_pursuit_break", Name: "蓄力断阵印", ExclusiveGroup: "pursuit", Category: "pursuit",
		Description: "每回合限 1 次：首领进入明牌蓄力时，自动扰阵打击并附加 1 层破绽",
	},
}

var FormationCatalog = []FormationSpec{
	{ID: "tianfu", Name: "天覆阵", Element: "metal", Description: "全队攻击 +8%，每 3 次友方行动召唤天雷补伤"},
	{ID: "dizai", Name: "地载阵", Element: "earth", Description: "全队防御 +12%，每波开场全队额外获得 +120 护盾"},
	{ID: "fengyang", Name: "风扬阵", Element: "wood", Description: "每波开场全队行动条 +120（一次性抢先手）"},
	{ID: "yunchui", Name: "云垂阵", Element: "water", Description: "全队治疗与护盾效果 +14%"},
	{ID: "huyi", Name: "虎翼阵", Element: "fire", Description: "破绽每层增伤额外 +3%，乾坤共鸣充能 +10%"},
}

// WeeklyWuXingCatalog cycles deterministically on UTC+8 Monday 05:00.
// Every week pairs 1 positive build incentive + 1 gentle tactical challenge (no new daily/weekly chores).
var WeeklyWuXingCatalog = []WeeklyWuXingSpec{
	{
		ID: "wuxing_metal", Element: "metal", Name: "金周 · 锐金破势",
		IncentiveDesc: "攻击带【破绽】敌方时暴击/增伤 +18%",
		ChallengeDesc: "敌方入场自带 8% 锐金护盾（推荐用破甲斩/破盾被动）",
		BonusCoinsPct: 10,
	},
	{
		ID: "wuxing_wood", Element: "wood", Name: "木周 · 青木生发",
		IncentiveDesc: "驱散或治疗友方时额外 +6 乾坤共鸣",
		ChallengeDesc: "首领每 3 次行动自我回复 5% 气血",
		BonusCoinsPct: 10,
	},
	{
		ID: "wuxing_water", Element: "water", Name: "水周 · 灵水易势",
		IncentiveDesc: "每 2 轮交替触发【灵气激荡(技能耗火-1)】与【剑意锋芒(普攻+30%)】",
		ChallengeDesc: "敌方行动条推进速度 +8%",
		BonusCoinsPct: 10,
	},
	{
		ID: "wuxing_fire", Element: "fire", Name: "火周 · 离火焚阵",
		IncentiveDesc: "乾坤共鸣阵伤害 +25%，每次友方行动额外 +4 共鸣",
		ChallengeDesc: "敌方攻击力 +10%",
		BonusCoinsPct: 10,
	},
	{
		ID: "wuxing_earth", Element: "earth", Name: "土周 · 厚土镇岳",
		IncentiveDesc: "【守势】或反震壁抵挡攻击时，全队获 120 护盾并下击增伤 +10%",
		ChallengeDesc: "首领明牌蓄力大招威力 +12%",
		BonusCoinsPct: 10,
	},
}

var RegionCatalog = []RegionSpec{
	{
		ID: "huliyun", Name: "葫云观", PlateKey: "delivery/scenes/bg-battle-huliyun.png", DifficultyMult: 1.0,
		HeroSlots:  [][2]float64{{0.24, 0.74}, {0.32, 0.66}, {0.38, 0.80}, {0.18, 0.68}, {0.12, 0.79}},
		EnemySlots: [][2]float64{{0.64, 0.80}, {0.72, 0.66}, {0.79, 0.75}, {0.86, 0.82}},
		BossSlot:   [2]float64{0.72, 0.74},
	},
	{
		ID: "taoxi", Name: "桃溪桥畔", PlateKey: "delivery/scenes/bg-battle-peach.png", DifficultyMult: 1.08,
		HeroSlots:  [][2]float64{{0.22, 0.75}, {0.30, 0.67}, {0.36, 0.80}, {0.17, 0.69}, {0.11, 0.80}},
		EnemySlots: [][2]float64{{0.64, 0.79}, {0.72, 0.67}, {0.80, 0.75}, {0.86, 0.82}},
		BossSlot:   [2]float64{0.72, 0.73},
	},
	{
		ID: "qinghuang", Name: "青篁石庭", PlateKey: "delivery/scenes/bg-battle-qinghuang.png", DifficultyMult: 1.15,
		HeroSlots:  [][2]float64{{0.24, 0.74}, {0.32, 0.66}, {0.38, 0.80}, {0.18, 0.68}, {0.12, 0.79}},
		EnemySlots: [][2]float64{{0.64, 0.80}, {0.72, 0.66}, {0.79, 0.75}, {0.86, 0.82}},
		BossSlot:   [2]float64{0.72, 0.74},
	},
	{
		ID: "mozhao", Name: "墨沼石台", PlateKey: "delivery/scenes/bg-battle-inkmarsh.png", DifficultyMult: 1.24,
		HeroSlots:  [][2]float64{{0.23, 0.75}, {0.31, 0.67}, {0.37, 0.80}, {0.18, 0.69}, {0.12, 0.80}},
		EnemySlots: [][2]float64{{0.64, 0.80}, {0.72, 0.66}, {0.80, 0.75}, {0.86, 0.82}},
		BossSlot:   [2]float64{0.72, 0.74},
	},
	{
		ID: "yuelian", Name: "月莲池", PlateKey: "delivery/scenes/bg-battle-moonlotus.png", DifficultyMult: 1.32,
		HeroSlots:  [][2]float64{{0.24, 0.74}, {0.32, 0.66}, {0.38, 0.80}, {0.18, 0.68}, {0.12, 0.79}},
		EnemySlots: [][2]float64{{0.64, 0.80}, {0.72, 0.66}, {0.79, 0.75}, {0.86, 0.82}},
		BossSlot:   [2]float64{0.72, 0.74},
	},
	{
		ID: "yunfeng", Name: "云峰灵台", PlateKey: "delivery/scenes/bg-battle-yunfeng.png", DifficultyMult: 1.42,
		HeroSlots:  [][2]float64{{0.24, 0.74}, {0.32, 0.66}, {0.38, 0.80}, {0.18, 0.68}, {0.12, 0.79}},
		EnemySlots: [][2]float64{{0.64, 0.80}, {0.72, 0.66}, {0.79, 0.75}, {0.86, 0.82}},
		BossSlot:   [2]float64{0.72, 0.74},
	},
}

var CurioCatalog = []CurioSpec{
	// 剑破流 (sword_break): cross-teammate shield-break, vulnerability detonation & burst synergy
	{ID: "curio_break_tide", Name: "破势回潮", School: "sword_break", Description: "任一队友击碎敌方护盾或打断首领蓄力时，全队灵火 +3 且全员行动条 +250", Kind: "break_tide", Value: 3},
	{ID: "curio_vuln_detonate", Name: "破绽引爆", School: "sword_break", Description: "敌方【破绽】叠满 5 层时自动引爆造成 10% 最大气血真伤（封顶 900），降至 2 层并共鸣 +18", Kind: "vuln_detonate", Value: 900},
	{ID: "mirror_breaker", Name: "玄镜破煞符", School: "sword_break", Description: "全队破盾效率 +35%，对蓄力目标伤害 +20%", Kind: "break_pct", Value: 35},
	{ID: "vuln_resonator", Name: "破绽共鸣印", School: "sword_break", Description: "敌方每层【破绽】额外增伤 +5%", Kind: "vuln_bonus", Value: 5},

	// 镇岳流 (bastion_counter): shield/heal triggers ally follow-ups, double counter & wrath
	{ID: "curio_shield_blade", Name: "盾剑同鸣", School: "bastion_counter", Description: "队友施加护盾或治疗时，受术友方立即免费追击 1 发青玉飞剑（70% 攻，每回合限 1 次）", Kind: "shield_blade", Value: 70},
	{ID: "curio_guard_counter_burst", Name: "山岳连震", School: "bastion_counter", Description: "【守势】或【反震壁】抵挡攻击时，向攻击者施加 2 层【破绽】并双倍反震伤害", Kind: "guard_counter_burst", Value: 2},
	{ID: "curio_heal_wrath", Name: "甘露淬锋", School: "bastion_counter", Description: "友方受到治疗后获得【淬锋】，下次攻击伤害 +28%", Kind: "heal_wrath", Value: 28},
	{ID: "inkstone_bastion", Name: "玄砚壁垒", School: "bastion_counter", Description: "每波开场全队获得 240 护盾", Kind: "wave_shield", Value: 240},

	// 共鸣流 (harmony_surge): orb recycling, revive comeback & twin resonance bursts
	{ID: "curio_revive_resonance", Name: "绝处逢生印", School: "harmony_surge", Description: "友方触发【生生不息印】免死回生时，全队乾坤共鸣直接充满至 100 并全队获 260 护盾", Kind: "revive_resonance", Value: 260},
	{ID: "curio_orb_echo", Name: "润脉连珠", School: "harmony_surge", Description: "全队每累计消耗 6 点灵火，下次主动技能耗火 -1 且全队行动条 +120", Kind: "orb_echo", Value: 6},
	{ID: "curio_resonance_twin", Name: "双葫同鸣", School: "harmony_surge", Description: "释放【乾坤共鸣】后，全体敌方追加 2 层【破绽】且全队获得 200 护盾与 +2 灵火", Kind: "resonance_twin", Value: 200},
	{ID: "gourd_harmony", Name: "乾坤同鸣", School: "harmony_surge", Description: "全队共鸣充能效率 +35%", Kind: "resonance_pct", Value: 35},
}

var CurioSchoolCatalog = []CurioSchoolSpec{
	{ID: "sword_break", Name: "剑破共鸣·破军斩煞", Threshold: 2, Description: "同局 ≥2 剑破奇遇：攻击 ≥3 层破绽敌人无视 25% 防御，非首领残血 ≤15% 直接斩杀"},
	{ID: "bastion_counter", Name: "镇岳共鸣·坤元借力", Threshold: 2, Description: "同局 ≥2 镇岳奇遇：持有护盾期间主动攻击附带当前护盾 25% 附加伤害（封顶 450）"},
	{ID: "harmony_surge", Name: "共鸣共鸣·乾坤流转", Threshold: 2, Description: "同局 ≥2 共鸣奇遇：每次主动绝技额外 +10 乾坤共鸣，且【乾坤共鸣阵】威力 +35%"},
}

func FindCurio(id string) (CurioSpec, bool) {
	for _, c := range CurioCatalog {
		if c.ID == id {
			return c, true
		}
	}
	return CurioSpec{}, false
}

var AffixCatalog = []AffixSpec{
	{ID: "swift_tide", Name: "灵流急涌", Description: "敌我行动条推进 +20%，结算奖励 +15%", RewardPct: 15},
	{ID: "twin_boss", Name: "双煞并降", Description: "首领波次降临双墨沼魁，结算奖励 +30%", RewardPct: 30},
	{ID: "endless", Name: "无尽试炼", Description: "通关 3 波后可继续无尽挑战，随时撤离保留全部收益", RewardPct: 20},
}

// VowSpec defines one optional zero-P2W Trial Vow challenge bitmask (borrowed from xuanming trial-journal-v3).
type VowSpec struct {
	Bit         int    `json:"bit"`
	Mask        int    `json:"mask"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	CombatBonus int    `json:"combatBonus"` // Always 0: pure strategic challenge
}

const MaxVowMask = 0x0F

var VowCatalog = []VowSpec{
	{Bit: 0, Mask: 1, ID: "vow_no_heal", Name: "断泉硬抗", Description: "禁用友方技能治疗（护盾与免死印不受影响，倒逼护盾/破盾打断构筑）"},
	{Bit: 1, Mask: 2, ID: "vow_no_resonance", Name: "绝鸣孤勇", Description: "禁用全队乾坤共鸣，纯靠仙灵技能连携破阵"},
	{Bit: 2, Mask: 4, ID: "vow_iron_boss", Name: "玄甲魁首", Description: "首领墨沼魁开场额外获得 20% 护盾且更频繁蓄力"},
	{Bit: 3, Mask: 8, ID: "vow_tight_pace", Name: "疾风限刻", Description: "敌方行动条推进 +15%，拒绝拖延磨血"},
}

func VowNamesForMask(mask int) []string {
	out := make([]string, 0, 4)
	for _, v := range VowCatalog {
		if mask&v.Mask != 0 {
			out = append(out, v.Name)
		}
	}
	return out
}

func VowCountForMask(mask int) int {
	n := 0
	for _, v := range VowCatalog {
		if mask&v.Mask != 0 {
			n++
		}
	}
	return n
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

func FindOpening(id string) (OpeningSkillSpec, bool) {
	for _, o := range OpeningSkillCatalog {
		if o.ID == id {
			return o, true
		}
	}
	return OpeningSkillSpec{}, false
}

func FindPassive(id string) (PassiveSpec, bool) {
	for _, p := range PassiveCatalog {
		if p.ID == id {
			return p, true
		}
	}
	return PassiveSpec{}, false
}

func FindFormation(id string) FormationSpec {
	for _, f := range FormationCatalog {
		if f.ID == id {
			return f
		}
	}
	return FormationCatalog[0]
}

func FindWeeklyWuXing(id string) (WeeklyWuXingSpec, bool) {
	for _, w := range WeeklyWuXingCatalog {
		if w.ID == id {
			return w, true
		}
	}
	return WeeklyWuXingSpec{}, false
}

// CurrentWeeklyWuXing computes the deterministic WuXing weekly affix anchored on UTC+8 Monday 05:00.
func CurrentWeeklyWuXing(now time.Time) WeeklyWuXingSpec {
	cst := time.FixedZone("UTC+8", 8*3600)
	// Anchor: Monday 2026-01-05 05:00:00 UTC+8
	anchor := time.Date(2026, 1, 5, 5, 0, 0, 0, cst)
	localNow := now.In(cst)
	weeks := int(localNow.Sub(anchor) / (7 * 24 * time.Hour))
	if localNow.Before(anchor) {
		weeks--
	}
	idx := ((weeks % len(WeeklyWuXingCatalog)) + len(WeeklyWuXingCatalog)) % len(WeeklyWuXingCatalog)
	return WeeklyWuXingCatalog[idx]
}

// NormalizeSpiritLoadout validates opening + 2 mutually-exclusive passives, falling back to spirit defaults cleanly.
func NormalizeSpiritLoadout(spec SpiritSpec, openingID, passive1ID, passive2ID string) (string, string, string) {
	if _, ok := FindOpening(openingID); !ok {
		openingID = spec.DefaultOpening
	}
	p1, ok1 := FindPassive(passive1ID)
	if !ok1 {
		p1, _ = FindPassive(spec.DefaultPassive1)
	}
	p2, ok2 := FindPassive(passive2ID)
	if !ok2 || p2.ID == p1.ID || p2.ExclusiveGroup == p1.ExclusiveGroup {
		// Fallback to spirit's second default if distinct group, otherwise first distinct-group passive
		if cand, ok := FindPassive(spec.DefaultPassive2); ok && cand.ExclusiveGroup != p1.ExclusiveGroup {
			p2 = cand
		} else {
			for _, cand := range PassiveCatalog {
				if cand.ExclusiveGroup != p1.ExclusiveGroup {
					p2 = cand
					break
				}
			}
		}
	}
	return openingID, p1.ID, p2.ID
}

func HasAffix(affixes []string, target string) bool {
	for _, a := range affixes {
		if a == target {
			return true
		}
	}
	return false
}
