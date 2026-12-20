// Copyright (c) 2026 John Dewey

// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:

// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.

// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER
// DEALINGS IN THE SOFTWARE.

package cluster

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/avfs/avfs"
	"github.com/golang-jwt/jwt/v4"
	"github.com/spf13/viper"
	"go.opentelemetry.io/otel/attribute"
	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// clientFile is the name of the config of the CLI that apply writes, in the
// directory of the cluster file.
const clientFile = "osapi.yaml"

// checkClient fails when the run could not write the config of the CLI to
// path at its end, as its token would be lost: path is the config of the agent
// of this computer, or cluster, the cluster file; the file is not a config; or
// the user cannot write in its directory.
func checkClient(
	vfs avfs.VFS,
	cluster string,
	path string,
) error {
	dir := filepath.Dir(path)
	if agentIn(vfs, dir) {
		return fmt.Errorf("%s is the config of the agent of this computer, and apply writes the "+
			"config of the CLI there: give --file a cluster file in another directory",
			install.AgentConfig)
	}
	if same(vfs, cluster, path) {
		return fmt.Errorf("%s is the cluster file, and apply writes the config of the CLI there: "+
			"give the cluster file another name", path)
	}
	// With a value for each key, so a key that cannot be set fails now.
	if _, err := clientConfig(vfs, path, "url", "pin", "token"); err != nil {
		return err
	}
	tmp, err := vfs.CreateTemp(dir, clientFile+".*")
	if err != nil {
		return fmt.Errorf("apply writes the config of the CLI in the directory of the cluster "+
			"file: %w: give --file a cluster file in a directory that you can write", err)
	}
	//nolint:errcheck // the file has no content to lose
	_ = tmp.Close()
	//nolint:errcheck // a file that stays is empty
	_ = vfs.Remove(tmp.Name())

	return nil
}

// agentIn reports whether this computer has an agent with its config in dir.
func agentIn(
	vfs avfs.VFS,
	dir string,
) bool {
	_, err := vfs.Stat(install.AgentUnit)

	return err == nil && same(vfs, dir, filepath.Dir(install.AgentConfig))
}

// same reports whether a and b are one file that is there, by any path to it.
func same(
	vfs avfs.VFS,
	a string,
	b string,
) bool {
	infoA, errA := vfs.Stat(a)
	infoB, errB := vfs.Stat(b)

	return errA == nil && errB == nil && vfs.SameFile(infoA, infoB)
}

// writeClient writes the config of the CLI to path: url, pin, which is the
// fingerprint of the certificate of the API or "" for an http url, and token.
// The file holds the token, so its mode is 0600, also when the old file had
// a wider one. Its span has the path only.
func writeClient(
	ctx context.Context,
	vfs avfs.VFS,
	path string,
	url string,
	pin string,
	token string,
) (err error) {
	ctx, span := opspan.Start(ctx, tracerName, "cluster.client.write",
		attribute.String("osapi.path", path))
	defer func() { err = opspan.End(span, err) }()
	data, err := clientConfig(vfs, path, url, pin, token)
	if err != nil {
		return err
	}
	if err := atomicfile.Write(ctx, vfs, path, data, 0o600); err != nil {
		return fmt.Errorf("write the config of the CLI: %w", err)
	}

	return nil
}

// tokenLife is how long the token of the config of the CLI must still live,
// for apply to keep it: an admin token lives for 3 months.
const tokenLife = 30 * 24 * time.Hour

// savedToken is the admin token of the config of the CLI at path, or "" when
// the config is not for url, or when its token is not an admin token for each
// permission and each host that lives for tokenLife more. It does not check
// the signature: only the controller has the key.
func savedToken(
	vfs avfs.VFS,
	path string,
	url string,
) string {
	// A config that does not read has no token, and checkClient read it.
	//nolint:errcheck // see above
	data, _ := vfs.ReadFile(path)
	v := viper.New()
	v.SetConfigType("yaml")
	//nolint:errcheck // see above
	_ = v.ReadConfig(bytes.NewReader(data))
	token := v.GetString("controller.client.security.bearer_token")
	var claims authtoken.CustomClaims
	_, _, err := jwt.NewParser().ParseUnverified(token, &claims)
	if err != nil || v.GetString("controller.client.url") != url ||
		!slices.Contains(claims.Roles, types.RoleAdmin) ||
		len(claims.Permissions) > 0 || len(claims.Targets) > 0 ||
		claims.ExpiresAt != nil && time.Until(claims.ExpiresAt.Time) < tokenLife {
		return ""
	}

	return token
}

// clientConfig is the config file at path with url, pin, when there is one,
// and token as the settings of the client, and with its other keys and its
// comments. A file that is not there has none.
func clientConfig(
	vfs avfs.VFS,
	path string,
	url string,
	pin string,
	token string,
) ([]byte, error) {
	data, err := vfs.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read the config of the CLI: %w", err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if doc.IsZero() {
		// A file with no key can have comments.
		doc = yaml.Node{
			Kind: yaml.DocumentNode, HeadComment: strings.TrimSpace(string(data)),
			Content: []*yaml.Node{{}},
		}
	}
	for _, kv := range [][2]string{
		{"controller.client.url", url},
		{"controller.client.tls.fingerprint", pin},
		{"controller.client.security.bearer_token", token},
	} {
		if kv[1] == "" {
			continue
		}
		if err := setNode(doc.Content[0], strings.Split(kv[0], "."), kv[1]); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	err = enc.Encode(&doc)

	return out.Bytes(), err
}

// setNode sets the key at path under n to value. It adds each map that is not
// there, and keeps the comments of a value that is. The names of the keys
// match in any case, as they do when osapi reads the file.
func setNode(
	n *yaml.Node,
	path []string,
	value string,
) error {
	if len(path) == 0 {
		n.Kind, n.Tag, n.Style, n.Value = yaml.ScalarNode, "!!str", 0, value
		n.Content, n.Alias = nil, nil

		return nil
	}
	if n.IsZero() || n.Tag == "!!null" {
		n.Kind, n.Tag, n.Value = yaml.MappingNode, "!!map", ""
	}
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d is not a map, so apply cannot set %s in it", n.Line,
			strings.Join(path, "."))
	}
	for i := 0; i < len(n.Content); i += 2 {
		if strings.EqualFold(n.Content[i].Value, path[0]) {
			return setNode(n.Content[i+1], path[1:], value)
		}
	}
	v := &yaml.Node{}
	n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: path[0]}, v)

	return setNode(v, path[1:], value)
}
