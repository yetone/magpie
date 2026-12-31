package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Claude Code's interactive mode takes --json-schema and does nothing with
// it (2.1.316: its StructuredOutput tool is -p's alone), so a request with
// a JSON schema is given an answer tool of magpie's, through the bridge's
// MCP server like the client's tools: its input schema is the request's,
// magpie checks each call against it, and the answer is the input of the
// call that fits, told when the turn's result comes. A call that doesn't
// fit is told why and made again, as -p's is; a turn that ends with no
// call is asked for one once.

// answerToolName is the answer tool's name, unless a client's tool has it.
const answerToolName = "StructuredOutput"

const answerToolDescription = "Use this tool to give your final answer, as its input, in the shape its input schema asks. Call it once, at the end of your work, instead of answering in words."

// answerTool is the tool a request with a schema is answered through, named
// apart from the client's tools.
func answerTool(tools []Tool, schema json.RawMessage) Tool {
	return Tool{Name: freeToolName(tools, answerToolName, ""), Description: answerToolDescription, Schema: cliSchema(schema)}
}

// answerAsk asks a turn that ended without the answer tool for its call.
func answerAsk(name string) string {
	return "Give your final answer now by calling the " + name + " tool, with the answer as its input."
}

// noSchemaLoads refuses every $ref outside the schema itself: a schema is
// the caller's, and nothing it names is fetched or read.
type noSchemaLoads struct{}

func (noSchemaLoads) Load(url string) (any, error) {
	return nil, fmt.Errorf("the schema refers to %s, outside itself", url)
}

// mostSchemaWork is what compiling a request's schema may take, and again
// each check of a call against it: about 2 s and 200 MB. 9,000 schemas
// with 3,000 patterns take a third of it. Without a bound, a schema of 1
// KB whose definitions each refer twice to the next took hours, and one
// of 9 KB with three long patterns 400 MB.
const mostSchemaWork = 20_000_000

// mostSchemaSaid is how much is told of what is wrong with a schema, or
// with a call: 1 KB of schema can have 32 MB to say.
const mostSchemaSaid = 8 << 10

// schemaWhy is err in at most about mostSchemaSaid bytes.
func schemaWhy(err error) string {
	var long interface{ Short(most int) string }
	if errors.As(err, &long) {
		return cutBytes(long.Short(mostSchemaSaid), 2*mostSchemaSaid)
	}
	return cutBytes(err.Error(), mostSchemaSaid)
}

// compileAnswerSchema compiles a request's schema to check the answer
// tool's calls against: as draft-07 without a $schema of its own, as
// Claude Code's -p reads one.
func compileAnswerSchema(raw json.RawMessage) (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("the JSON schema isn't valid JSON: %v", err)
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft7)
	c.UseLoader(noSchemaLoads{})
	c.MostWork(mostSchemaWork)
	const loc = "urn:answer.json"
	if err := c.AddResource(loc, doc); err != nil {
		return nil, fmt.Errorf("the JSON schema can't be used: %v", err)
	}
	s, err := c.Compile(loc)
	if err != nil {
		return nil, fmt.Errorf("the JSON schema can't be used: %s", schemaWhy(err))
	}
	return s, nil
}

// answer takes a call of the answer tool: the answer when it fits the
// schema, kept for the turn's result; why not, for the model to call it
// again, when it doesn't.
func (r *subscriptionRun) answer(w http.ResponseWriter, args json.RawMessage) {
	r.mu.Lock()
	schema := r.answerSchema
	r.mu.Unlock()
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(args))
	if err == nil {
		err = schema.ValidateWithin(v, mostSchemaWork)
	}
	if err != nil {
		text := "The input doesn't fit the schema: " + schemaWhy(err) + "\nCall the tool again with input that fits."
		var much *jsonschema.TooMuchWorkError
		if errors.As(err, &much) { // neither fits nor doesn't
			text = "The input can't be checked against the schema: " + much.Error() + ".\nCall the tool again with shorter, simpler input."
		}
		writeJSON(w, 200, mcpToolResult{Content: []map[string]any{{"type": "text", "text": text}}, IsError: true})
		return
	}
	r.mu.Lock()
	r.answerArgs = slices.Clone(args)
	r.mu.Unlock()
	writeJSON(w, 200, mcpToolResult{Content: []map[string]any{{"type": "text", "text": "Answer received."}}})
}

// takeAnswer is the turn's answer, if a call gave one, and forgets it.
func (r *subscriptionRun) takeAnswer() json.RawMessage {
	r.mu.Lock()
	defer r.mu.Unlock()
	a := r.answerArgs
	r.answerArgs = nil
	return a
}
