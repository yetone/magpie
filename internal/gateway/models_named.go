package gateway

// namedAsShown gives each row a name the same as its display_name, where
// it has a display_name and no name of its own (DeepSeek Harness's, set
// apart in listModels). An OpenAI-style list names a model by name where
// it isn't Anthropic's: Oh-My-Pi's proxy discovery (discoverProxyModels,
// omp 19.8.6 model-discovery.ts) names a row by its name alone, then by
// its bundled catalog's or the id, so a custom provider of omp's on
// magpie's /v1/models showed every model by its id (asterwyx on X). So do
// OpenRouter's readers (Cline, Kilo). Every client the list is for keeps
// reading the model by its id: Claude Desktop (its gateway discovery reads
// id and display_name), Claude Code, Cursor (id, api_types, capabilities),
// Cindy and Dim (display_name before name), and magpie's own Remote
// magpie provider (catalog's liveModel: display_name first, name only for
// a row with no id). A row with no display_name is left as it is.
func namedAsShown(rows ...map[string]any) {
	for _, m := range rows {
		if m == nil {
			continue
		}
		if _, ok := m["name"]; ok {
			continue
		}
		if d, ok := m["display_name"].(string); ok && d != "" {
			m["name"] = d
		}
	}
}
