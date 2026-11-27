package native

import (
	"context"
	container "laz/internal/agent/common/command"
	"strings"
)

type fakeRunner struct {
	showconf  string
	saveError error
	results   []container.Result
	errs      []error
	argvs     [][]string
	stdins    [][]byte
}

func (f *fakeRunner) Run(_ context.Context, argv []string, stdin []byte, _ int) (container.Result, error) {
	f.argvs = append(f.argvs, append([]string(nil), argv...))
	f.stdins = append(f.stdins, append([]byte(nil), stdin...))
	idx := len(f.argvs) - 1
	var res container.Result
	if idx < len(f.results) {
		res = f.results[idx]
	}
	if idx < len(f.errs) {
		return res, f.errs[idx]
	}
	for _, arg := range argv {
		if arg == "showconf" && f.showconf != "" {
			res.Stdout = f.showconf
		}
	}
	if len(argv) >= 3 && strings.HasSuffix(argv[len(argv)-3], "awg-quick") && argv[len(argv)-2] == "save" && f.saveError != nil {
		return res, f.saveError
	}
	return res, nil
}

func applyPeer(client *Client, ctx context.Context, key string, options PeerOptions) error {
	command, err := client.PreparePeer(key, options)
	if err != nil {
		return err
	}
	return client.SetPeer(ctx, command)
}

func applyInterface(client *Client, ctx context.Context, config InterfaceConfig) error {
	command, err := client.PrepareInterface(config)
	if err != nil {
		return err
	}
	return client.SetInterfaceConfig(ctx, command)
}
