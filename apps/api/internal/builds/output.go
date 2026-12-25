package builds

import (
	"encoding/json"

	control "github.com/moby/buildkit/api/services/control"
)

const maxOutputBytes = 64 << 10

// buildOutput renders BuildKit progress as plain text, keeping only the tail.
type buildOutput struct {
	text    []byte
	steps   map[string]string
	current string
}

// Undecodable progress is skipped; it never decides the build result.
func (o *buildOutput) addTrace(aux json.RawMessage) {
	var encoded []byte
	var status control.StatusResponse
	if json.Unmarshal(aux, &encoded) != nil || status.UnmarshalVT(encoded) != nil {
		return
	}
	for _, vertex := range status.Vertexes {
		if _, seen := o.steps[vertex.Digest]; !seen && vertex.Started != nil {
			if o.steps == nil {
				o.steps = make(map[string]string)
			}
			o.steps[vertex.Digest] = vertex.Name
			o.step(vertex.Digest)
		}
	}
	for _, log := range status.Logs {
		o.step(log.Vertex)
		o.write(string(log.Msg))
	}
}

// Parallel steps interleave, so name the step again whenever it changes.
func (o *buildOutput) step(digest string) {
	if digest != o.current {
		o.current = digest
		o.line("=> " + o.steps[digest])
	}
}

func (o *buildOutput) line(text string) {
	if len(o.text) > 0 && o.text[len(o.text)-1] != '\n' {
		o.write("\n")
	}
	o.write(text + "\n")
}

func (o *buildOutput) write(text string) {
	o.text = append(o.text, text...)
	if len(o.text) > 2*maxOutputBytes {
		o.text = append(o.text[:0], o.text[len(o.text)-maxOutputBytes:]...)
	}
}
