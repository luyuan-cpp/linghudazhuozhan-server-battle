# 《灵葫大作战》独立多人实时战斗服 (`linghudazhuozhan-server-battle`)

零第三方依赖的独立 Go 多人实时泡泡竞技与合作探险战斗服（不依赖 `xuanming-server-mmo` 战斗服），原生内置 RFC 6455 WebSocket + CORS 预检放行 + Unity `JsonUtility` 扁平数组协议，统一支持 PC / 移动鸿蒙 / 国内外 WebGL 小游戏与主机预留。

## 核心能力

- **20Hz 权威实时模拟**：15×13 格棋盘、拐角平滑、连环引爆、被困水泡 4 秒救援与铜针自救、推箱、踢泡、抢包山与合作探险 3 波首领（盘龙铜灯兽 + 露玉水团）。
- **5 种可玩模式 + 4 种联机房间词缀**：`classic_pvp`、`bun_grab`、`box_push`、`soccer_kick`、`coop_expedition`；词缀 `standard`、`speed_festival`、`chain_fire`、`treasure_drop`（全员对称零数值售卖）。
- **1–4 人随时开玩**：1 人房秒配服务器 AI 随时开局，2–4 人实时开黑；支持 HMAC-SHA256 短期票据建连与断线重连。
- **平台解耦对接**：`POST /internal/rooms/create`（建房）+ `/ws`（票据建连/重连）+ 3 次退避重试 HMAC 签名结算回调 `POST /internal/settlement`。

## 测试与运行

```powershell
go test -v ./...
go run ./cmd/lh-battle
```
