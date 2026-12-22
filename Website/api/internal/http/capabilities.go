package httpapi

import "pibot/shared/core/control"

// DashboardCapabilities describes the implemented dashboard contracts. A supported
// action may still require a connected bot, sufficient permissions or an active plan.
type DashboardCapabilities struct {
	Version  int                          `json:"version"`
	Actions  []string                     `json:"actions"`
	Features []control.FeatureCatalogItem `json:"features"`
}

func dashboardCapabilities() DashboardCapabilities {
	return DashboardCapabilities{
		Version: 1,
		Actions: []string{
			"start_session", "stop_session", "restart_session", "logout", "remove_number",
			"status", "activity_chart", "activity_report", "stats", "topcommands", "topusers",
			"users", "user_info", "adduser", "deluser", "setlevel", "setlimit", "resetlimit", "ban", "unban", "listban",
			"allow_wa", "unallow_wa", "groups", "addgroup", "delgroup", "groupinfo",
			"groupon", "groupoff", "leavegroup", "groupmessages", "grouprules",
			"groupwarns", "groupwarns_clear", "groupmodconfig", "groupnotes_list",
			"groupnotes_save", "groupnotes_delete", "groupclone", "groupmodlogs",
			"grouplockdown", "groupannounce", "groupmode", "groupguard", "features",
			"feat_global", "toggle_feature", "setprefix", "scope", "public", "maintenance",
			"commands", "command_toggle", "command_role", "feat_group", "feat_user",
			"send", "sendgroup", "sendmedia", "queue", "antiban", "antiban_toggle", "safemode", "typing_toggle", "setdelay", "ratelimit", "pausequeue", "resumequeue", "clearqueue",
			"schedule", "schedules", "delschedule", "broadcast", "broadcast_preview", "broadcast_history",
		},
		Features: control.CatalogFeatures(),
	}
}
