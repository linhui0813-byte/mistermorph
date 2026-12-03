package channelopts

import (
	"strings"

	"github.com/quailyquaily/mistermorph/agent"
	"github.com/quailyquaily/mistermorph/internal/channelruntime/wecom"
)

func WeComOptionsFromReader(r ConfigReader) (wecom.Options, agent.Config) {
	return wecom.Options{
		BotID:           strings.TrimSpace(r.GetString("wecom.chat.bot_id")),
		Secret:          strings.TrimSpace(r.GetString("wecom.chat.secret")),
		AllowedUserIDs:  r.GetStringSlice("wecom.chat.allowed_user_ids"),
		AllowedGroupIDs: r.GetStringSlice("wecom.chat.allowed_group_ids"),
		TaskTimeout:     r.GetDuration("timeout"),
	}, agentLimitsFromReader(r).NormalizeForRuntime().ToConfig()
}
