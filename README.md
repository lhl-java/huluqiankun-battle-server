# 《葫里乾坤》独立多人联机权威战斗服 (`huluqiankun-battle-server`)

零外部依赖的 Go 1.24 独立多人实时协作战斗服（彻底解耦 `xuanming-server-mmo` 旧回合战斗服），为《葫里乾坤》全平台客户端（PC / 原生移动鸿蒙 / 微信抖音快手等 WebGL 小游戏 / 主机预留）提供 **WSS / WS + HTTPS** 权威联机战斗服务。

## 核心能力
- **1~5 人弹性实时权威联机 ATB 回合协作**：覆盖 4 首发仙灵 16 招完整技能（`char_001` 葫小满 / `char_002` 桃枝 / `char_003` 砚山 / `char_004` 铃溪，允许好友任选重复仙灵五黑）、6 秘境战区（5 友方站位 + 4 敌方站位不重叠）、苔团（`mob_001`）与墨沼魁（`boss_001`），附 22 组特效事件键。
- **克制且高乐趣的联机扩展**：共享乾坤共鸣（`fx_001_summon`）、波次间联机奇遇三选一（权威 3 次灵骰重随 + 2 次跳过换灵粹）、秘境词缀（`swift_tide` / `twin_boss` / `endless` 无尽试炼）、3/6/12 分钟随时开黑节奏、4 格防刷屏快捷信号、互补职能轻羁绊。
- **零 Pay-to-Win 视觉共享**：支持全队共享房内春节招财道场主题/共鸣特效，快照硬字段 `visualCombatBonus: 0`。
- **工程健壮性**：HMAC-SHA256 票据鉴权、断线重连 `sessionID` 防旧连接误踢保护、Ping/Pong 延迟探测、战后幂等结算回调平台服、全路由 CORS 预检与 Unity `JsonUtility` 扁平数组兼容。

## 运行与测试

```powershell
go test -race -v ./...
go run ./cmd/battle-server -addr :19300 -platform-url http://127.0.0.1:19280
```
