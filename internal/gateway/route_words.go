package gateway

import "sync"

// failWords are why a try failed, or an account rests (Rest.Why,
// RouteTry.Fail), in words.
var failWords = sync.OnceValue(func() map[string]string {
	return map[string]string{
		"credit": "out of credit", "quota": "allowance used up", "rate": "rate limited", "auth": "sign-in or key refused",
		"other": "failed", "canceled": "the agent canceled it", "overloaded": "the vendor is overloaded", "unreached": "couldn't be reached",
		"offline": "this computer is offline", "proxy": "the proxy failed", "overflow": "too long for the model", "slow": "too slow to start",
		"restricted": "the account is restricted", "suspended": "the key is suspended", "cut": "the reply was cut off", "refused": "the vendor refused the request",
		"local_capacity": "all its slots were taken", "plugin_runtime": "the Bun its plugin runs on is not ready", "plugin_unsafe": "its plugin has to be updated first", "plugin_not_loaded": "its plugin isn't loaded", "conversation_held": "its plugin paused this conversation", "plugin_stuck": "a plugin held the plugin host", "effort": "refused the effort", "shape": "refused the request's form",
		// asked again of the same one, the request changed as it needs
		"foreign": "another account sealed its reasoning", "floor": "gives no reply that short", "sight": "refused an image",
		"toolimages": "refused an image in a tool's output", "update": "refused a change of effort", "room": "no room left for the reply",
		"verify": "the account has to be verified with its vendor", "prompt": "refused the agent's system prompt", "loop": "the reply went round in a loop",
	}
})

// leftWords are why one was left out (leftWhy) in words.
var leftWords = sync.OnceValue(func() map[string]string {
	return map[string]string{
		"no_credits": "allowance used up, and it isn't to spend credits", "usage_unread": "its usage can't be read", "budget": "its provider's budget is spent",
		"spend_unread": "what it has spent can't be read", "spend_cap": "the key's spend cap is reached", "usage_pace": "kept to its pace: more of a usage window is used than is free to use so far", "usage_cap": "its usage cap is reached", "model_off": "turned off for this model",
		"not_allowed": "not for this gateway key, agent or group", "no_stand_in": "doesn't stand in for another model",
		"context_window": "the request is longer than its context window", "not_listed": "doesn't list the model", "other": "left out",
	}
})

// FailWords and LeftWords are the two for the CLI; a code with no words is
// told as it is.
func FailWords(code string) string { return inWords(failWords(), code) }
func LeftWords(code string) string { return inWords(leftWords(), code) }

func inWords(m map[string]string, code string) string {
	if w := m[code]; w != "" {
		return w
	}
	return code
}
