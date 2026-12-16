package usage

import "testing"

// A vLLM deployment serves DeepSeek V4.1 Flash 1214 under several
// served-model-name aliases, one of them the OpenUncensored repo's name for
// the build
// (OpenUncensored/DeepSeek-V4.1-Flash-1214-Uncensored), and its replies
// name the base model (DeepSeek-V4.1-Flash-1214): the Routing page marked
// the call as a swap to another model. The suffix names the same model,
// not another one; a qualifier that names a model of its own stays one.
func TestSwappedUncensoredTail(t *testing.T) {
	for _, c := range [][2]string{
		{"OpenUncensored/DeepSeek-V4.1-Flash-1214-Uncensored", "DeepSeek-V4.1-Flash-1214"},
		{"DeepSeek-V4.1-Flash-1214", "OpenUncensored/DeepSeek-V4.1-Flash-1214-Uncensored"},
		{"openuncensored/deepseek-v4.1-flash-1214_uncensored", "DeepSeek-V4.1-Flash-1214"},
	} {
		if Swapped(c[0], c[1]) {
			t.Errorf("%s answered as %s is the model asked for", c[0], c[1])
		}
	}
	for _, c := range [][2]string{
		{"OpenUncensored/DeepSeek-V4.1-Pro-1214-Uncensored", "DeepSeek-V4.1-Flash-1214"},
		{"deepseek-v4.1-flash-uncensored", "deepseek-v4.1-pro"},
		{"deepseek-v4.1-flash-thinking", "deepseek-v4.1-flash"},
	} {
		if !Swapped(c[0], c[1]) {
			t.Errorf("%s answered as %s is another model", c[0], c[1])
		}
	}
}

// A row kept marked swapped before the uncensored suffix was known is read
// back as not swapped; a real swap stays one.
func TestKeptRowUncensoredNotSwapped(t *testing.T) {
	c := &rowChunk{}
	c.add(Row{Record: Record{Model: "OpenUncensored/DeepSeek-V4.1-Flash-1214-Uncensored", Served: "DeepSeek-V4.1-Flash-1214"}, Swapped: true}, "", 0, false)
	c.add(Row{Record: Record{Model: "OpenUncensored/DeepSeek-V4.1-Pro-1214-Uncensored", Served: "DeepSeek-V4.1-Flash-1214"}, Swapped: true}, "", 1, false)
	for _, chunk := range []*rowChunk{c, c.pack().unpack()} {
		if chunk.row(0).Swapped || !chunk.row(1).Swapped {
			t.Fatalf("uncensored %v, other model %v", chunk.row(0).Swapped, chunk.row(1).Swapped)
		}
	}
}
