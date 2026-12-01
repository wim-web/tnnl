// This CLI runs the real update command against release files supplied by the test.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"

	"github.com/wim-web/tnnl/cmd"
	_ "github.com/wim-web/tnnl/cmd/update"
)

type releaseFiles string

func (dir releaseFiles) RoundTrip(req *http.Request) (*http.Response, error) {
	if dir == "" {
		return nil, fmt.Errorf("unexpected release request: %s", req.URL)
	}
	name := path.Base(req.URL.Path)
	if name == "latest" {
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": {req.URL.JoinPath("..", "tag", "v1.2.3").String()}},
			Body:       http.NoBody,
		}, nil
	}
	file, err := os.Open(filepath.Join(string(dir), name))
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Body: file}, nil
}

func main() {
	http.DefaultClient.Transport = releaseFiles(os.Getenv("TNNL_TEST_RELEASE_DIR"))
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
