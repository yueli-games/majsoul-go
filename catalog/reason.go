package catalog

// Reason describes the outstanding work for an RPC with StatusListed.
// It is separate from verification status and does not indicate an error
// from the live service.
type Reason string

const (
	ReasonBilling    Reason = "billing"
	ReasonGame       Reason = "game"
	ReasonIdentity   Reason = "identity"
	ReasonPrivileged Reason = "privileged"
	ReasonRouting    Reason = "routing"
	ReasonRules      Reason = "rules"
	ReasonSchema     Reason = "schema"
)

// Description gives the Chinese explanation used in the offline handbook.
func (r Reason) Description() string {
	switch r {
	case ReasonBilling:
		return "涉及支付渠道订单、收据或履约，缺少对应平台的完整交易流程"
	case ReasonGame:
		return "依赖 FastTest 对局连接、独立认证和牌桌状态"
	case ReasonIdentity:
		return "涉及账号注册、身份核验、凭据或账号生命周期，需专门的授权流程"
	case ReasonPrivileged:
		return "属于管理或调试指令，普通玩家客户端不开放"
	case ReasonRouting:
		return "涉及路由迁移，缺少目标路由确认和迁移后的会话管理"
	case ReasonRules:
		return "尚未确认强制完成挑战任务的玩家权限、消耗和前置条件"
	case ReasonSchema:
		return "目标协议缺少请求或响应消息定义，无法生成可靠的类型"
	}
	return ""
}

type deferral struct {
	reason  Reason
	summary string
}
