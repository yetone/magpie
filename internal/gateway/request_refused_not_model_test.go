package gateway

import "testing"

// A 400 about what the request carries, whose message ends in "model."
// and whose JSON then says "invalid_request_error" or a code such as
// "unsupported_value", is not the model unserved: ChatGPT answered a
// fingerprint probe's audio "Audio input is not supported by this model."
// on three Plus accounts, each was remembered for a day as lacking
// gpt-6.3-astra, and once the fourth reached its usage cap, Codex was
// told every account was at its cap while three had room. The type and
// code words glued with "_" are not the vendor saying the model is
// invalid or unsupported.
func TestRequestRefusalIsNotModelUnserved(t *testing.T) {
	for _, body := range []string{
		`{"error":{"message":"Audio input is not supported by this model.","type":"invalid_request_error","param":null,"code":null}}`,
		`{"error":{"message":"Unsupported parameter: 'temperature' is not supported with this model.","type":"invalid_request_error","param":"temperature","code":"unsupported_parameter"}}`,
		`{"error":{"message":"Image input is not supported for this model.","type":"invalid_request_error","param":"input","code":"unsupported_value"}}`,
	} {
		if modelRefused(400, []byte(body)) {
			t.Errorf("modelRefused true for a refusal of the request's content: %s", body)
		}
	}
	for _, body := range []string{
		`{"error":{"message":"The 'gpt-6-sol' model is not supported when using Codex with a ChatGPT account.","type":"invalid_request_error","code":"model_not_found"}}`,
		`{"error":{"message":"The model gpt-x is invalid.","type":"invalid_request_error"}}`,
		`{"error":{"message":"Invalid model: gpt-x"}}`,
		`{"error":{"message":"model gpt-x unsupported"}}`,
		`{"error":{"message":"model gpt-x is unknown"}}`,
	} {
		if !modelRefused(400, []byte(body)) {
			t.Errorf("modelRefused false for the model refused: %s", body)
		}
	}
}
