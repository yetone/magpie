package provider

// DeepSeekOwnAnthropic reports whether p targets DeepSeek's own Anthropic
// API directly (not an account sign-in, not a plugin, host == api.deepseek.com).
func (p Provider) DeepSeekOwnAnthropic() bool {
	return p.Account == nil && !p.IsPlugin() && HostOf(p.Base(Anthropic)) == DeepSeekHost
}

// TakesNativeFetch says whether NativeFetch has any effect on p: p reaches
// DeepSeek's own Anthropic API directly. The editor offers native-fetch only
// then.
func (p Provider) TakesNativeFetch() bool {
	return p.DeepSeekOwnAnthropic()
}
