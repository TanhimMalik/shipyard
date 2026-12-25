package builds

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	control "github.com/moby/buildkit/api/services/control"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func buildTestTrace(t *testing.T, status *control.StatusResponse) string {
	t.Helper()
	encoded, err := status.MarshalVT()
	if err != nil {
		t.Fatal(err)
	}
	return `{"id":"moby.buildkit.trace","aux":"` + base64.StdEncoding.EncodeToString(encoded) + `"}` + "\n"
}

func TestFailedBuildKeepsReadableStepOutput(t *testing.T) {
	started := timestamppb.Now()
	stream := buildTestTrace(t, &control.StatusResponse{Vertexes: []*control.Vertex{
		{Digest: "a", Name: "[1/2] FROM golang", Started: started}, {Digest: "b", Name: "[2/2] RUN go build"},
	}}) +
		`{"id":"moby.buildkit.trace","aux":"dHJhY2U="}` + "\n" +
		buildTestTrace(t, &control.StatusResponse{
			Vertexes: []*control.Vertex{{Digest: "b", Name: "[2/2] RUN go build", Started: started}},
			Logs:     []*control.VertexLog{{Vertex: "b", Msg: []byte("main.go:3: undefined")}, {Vertex: "b", Msg: []byte(": missing\n")}, {Vertex: "a", Msg: []byte("late layer")}},
		}) + `{"errorDetail":{"message":"exit code: 1"}}`
	_, err := (&Builder{docker: &builderTestEngine{stream: stream}, timeout: time.Second}).Build(t.Context(), builderTestInput(t))
	var buildError *BuildError
	if !errors.As(err, &buildError) {
		t.Fatalf("build error = %v", err)
	}
	want := "=> [1/2] FROM golang\n=> [2/2] RUN go build\nmain.go:3: undefined: missing\n=> [1/2] FROM golang\nlate layer\nERROR: exit code: 1\n"
	if buildError.Output != want {
		t.Errorf("output = %q, want %q", buildError.Output, want)
	}
}

func TestBuildOutputKeepsOnlyABoundedTail(t *testing.T) {
	var output buildOutput
	for range 100 {
		output.line(strings.Repeat("x", 8<<10))
	}
	output.line("last line")
	if len(output.text) > 2*maxOutputBytes || !strings.HasSuffix(string(output.text), "x\nlast line\n") {
		t.Errorf("kept %d bytes ending in %q", len(output.text), output.text[len(output.text)-20:])
	}
}

func TestMissingDockerfileIsExplainedInOutput(t *testing.T) {
	input := builderTestInput(t)
	if err := os.Remove(filepath.Join(input.CheckoutPath, "Dockerfile")); err != nil {
		t.Fatal(err)
	}
	_, err := (&Builder{docker: &builderTestEngine{}, timeout: time.Second}).Build(t.Context(), input)
	var buildError *BuildError
	if !errors.As(err, &buildError) || !strings.Contains(buildError.Output, "root Dockerfile must be a regular file") || strings.Contains(buildError.Output, input.CheckoutPath) {
		t.Fatalf("missing Dockerfile error = %v, output = %+v", err, buildError)
	}
}
