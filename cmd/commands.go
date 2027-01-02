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

package cmd

import (
	"context"
	"debug/buildinfo"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strings"
	"time"

	"github.com/avfs/avfs/vfs/osfs"
	"github.com/osapi-io/gohai/pkg/gohai/family"
	"github.com/spf13/viper"

	"github.com/osapi-io/osapi/internal/agent"
	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/behavior/verify"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/storekey"
	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/cli/commands/agentcmd"
	"github.com/osapi-io/osapi/internal/cli/commands/agentpolicy"
	"github.com/osapi-io/osapi/internal/cli/commands/agentprivileged"
	// The generated command groups register themselves in their init.
	_ "github.com/osapi-io/osapi/internal/cli/commands/all/gen"
	"github.com/osapi-io/osapi/internal/cli/commands/behaviordsl"
	"github.com/osapi-io/osapi/internal/cli/commands/chain"
	"github.com/osapi-io/osapi/internal/cli/commands/clidocs"
	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/internal/cli/commands/commanddsl"
	configcmd "github.com/osapi-io/osapi/internal/cli/commands/config"
	"github.com/osapi-io/osapi/internal/cli/commands/controllercmd"
	"github.com/osapi-io/osapi/internal/cli/commands/endpointdsl"
	"github.com/osapi-io/osapi/internal/cli/commands/extensioncmd"
	"github.com/osapi-io/osapi/internal/cli/commands/installcmd"
	"github.com/osapi-io/osapi/internal/cli/commands/join"
	"github.com/osapi-io/osapi/internal/cli/commands/migrationdsl"
	natsauthcmd "github.com/osapi-io/osapi/internal/cli/commands/natsauth"
	"github.com/osapi-io/osapi/internal/cli/commands/natsperms"
	"github.com/osapi-io/osapi/internal/cli/commands/natsserver"
	"github.com/osapi-io/osapi/internal/cli/commands/natssetup"
	"github.com/osapi-io/osapi/internal/cli/commands/pkicert"
	"github.com/osapi-io/osapi/internal/cli/commands/pkikey"
	"github.com/osapi-io/osapi/internal/cli/commands/pkilist"
	"github.com/osapi-io/osapi/internal/cli/commands/reconcilerdsl"
	"github.com/osapi-io/osapi/internal/cli/commands/role"
	"github.com/osapi-io/osapi/internal/cli/commands/sdk"
	"github.com/osapi-io/osapi/internal/cli/commands/signercmd"
	"github.com/osapi-io/osapi/internal/cli/commands/sinkdsl"
	"github.com/osapi-io/osapi/internal/cli/commands/skill"
	"github.com/osapi-io/osapi/internal/cli/commands/snapshot"
	"github.com/osapi-io/osapi/internal/cli/commands/token"
	"github.com/osapi-io/osapi/internal/cli/commands/vaultdsl"
	versioncmd "github.com/osapi-io/osapi/internal/cli/commands/version"
	"github.com/osapi-io/osapi/internal/cli/commands/xbuildcmd"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/certrotation"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/controller/jointoken"
	"github.com/osapi-io/osapi/internal/exec"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/internal/guide/sdktypes"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/provider/node/disk"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/secret/vault/natsvault"
	"github.com/osapi-io/osapi/internal/securitypolicy"
	"github.com/osapi-io/osapi/internal/skills"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/internal/wiring"
	sdkclient "github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/extension"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The commands of the local groups, which run in the CLI with no API, go
// under the root. Each group whose Deps has a field gets it here, made when
// a command runs, after the config is read.
func init() {
	command.Provide(token.Group, func() token.Deps {
		return token.Deps{Tokens: authtoken.New(), Config: tokenConfig{}, Audit: localAudit}
	})
	command.Provide(role.Group, func() role.Deps {
		return role.Deps{Config: tokenConfig{}}
	})
	command.Provide(configcmd.Group, func() configcmd.Deps {
		return configcmd.Deps{File: func() string { return viper.GetString("osapiFile") }}
	})
	command.Provide(join.Group, joinDeps)
	command.Provide(sdk.Group, sdkDeps)
	command.Provide(skill.Group, func() skill.Deps {
		return skill.Deps{
			Installed: skills.Installed(),
			Dev:       skills.Dev(),
			FS:        appFs,
			Version:   displayVersion,
		}
	})
	command.Provide(snapshot.Group, func() snapshot.Deps {
		return snapshot.Deps{
			Config: appConfig,
			FS:     appFs,
			Dial: func(
				ctx context.Context,
				conn config.NATSConnection,
			) (snapshot.JetStream, func(), error) {
				return snapshot.Dial(ctx, logger, conn)
			},
			Version: releaseVersion,
			Tracer:  startTracer,
			Audit:   localAudit,
		}
	})
	command.Provide(natsserver.Group, natsDeps)
	command.Provide(agentcmd.Group, agentDeps)
	command.Provide(controllercmd.Group, controllerDeps)
	command.Provide(signercmd.Group, signerDeps)
	command.Provide(natsauthcmd.Group, func() natsauthcmd.Deps {
		return natsauthcmd.Deps{FS: appFs, Config: appConfig, Audit: localAudit}
	})
	command.Provide(natsperms.Group, func() natsperms.Deps {
		return natsperms.Deps{Config: appConfig}
	})
	command.Provide(natssetup.Group, func() natssetup.Deps {
		return natssetup.Deps{
			Config:  appConfig,
			Logger:  logger,
			Prepare: bus.Prepare,
			Audit:   localAudit,
		}
	})
	command.Provide(pkikey.Group, pkiKeyDeps)
	validation.RegisterLookup(validation.RuleJetStreamNewKey, pkikey.NewKeyRule(pkiKeyDeps))
	command.Provide(pkilist.Group, func() pkilist.Deps {
		return pkilist.Deps{
			Keys: func() []pkikey.Key { return pkikey.Keys(pkiKeyDeps()) },
			Certs: func() []pki.Cert {
				return pki.ReadCerts(osfs.NewWithNoIdm(), config.CertSources(appConfig), time.Now())
			},
		}
	})
	command.Provide(pkicert.Group, func() pkicert.Deps {
		keys := pkiKeyDeps()

		return pkicert.Deps{
			FS:     osfs.NewWithNoIdm(),
			Certs:  func() []pki.CertSource { return config.CertSources(appConfig) },
			Now:    time.Now,
			Audit:  localAudit,
			Config: appConfig,
			Dial: func(ctx context.Context) (certrotation.KV, func(), error) {
				return keys.Dial(ctx)
			},
			Served: func(ctx context.Context) ([]byte, error) {
				return bus.ServedCert(ctx, appConfig.Controller.NATS)
			},
		}
	})
	command.Provide(installcmd.Group, installDeps)
	command.Provide(cluster.Group, clusterDeps)
	command.Provide(agentpolicy.Group, func() agentpolicy.Deps {
		return agentpolicy.Deps{
			Behaviors:  behavior.All,
			Collectors: collectors.List,
			Agent:      func() securitypolicy.Agent { return install.AgentFiles },
			FS:         osfs.NewWithNoIdm(),
		}
	})
	command.Provide(agentprivileged.Group, func() agentprivileged.Deps {
		return agentprivileged.Deps{
			FS:      osfs.NewWithNoIdm(),
			GOOS:    runtime.GOOS,
			EUID:    os.Geteuid,
			Enabled: privileged.EnabledPath,
			Groups: func(ctx context.Context, _ []string) (bool, error) {
				return applyGroups(ctx)
			},
			SudoUser: func() string { return os.Getenv("SUDO_USER") },
			Record:   privileged.Record,
			Audit:    localAudit,
			Tracer:   startTracer,
			Logger:   logger,
		}
	})
	command.Provide(commanddsl.Group, commandDSLDeps)
	command.Provide(endpointdsl.Group, endpointDSLDeps)
	command.Provide(behaviordsl.Group, behaviorDSLDeps)
	command.Provide(chain.Group, chainDeps)
	command.Provide(reconcilerdsl.Group, reconcilerDSLDeps)
	command.Provide(sinkdsl.Group, sinkDSLDeps)
	command.Provide(vaultdsl.Group, vaultDSLDeps)
	command.Provide(migrationdsl.Group, migrationDSLDeps)
	command.Provide(clidocs.Group, func() clidocs.Deps {
		return clidocs.Deps{
			Root:   rootCmd,
			DSLs:   dslPages,
			Pages:  referencePages,
			Tables: configTables,
		}
	})
	command.Provide(versioncmd.Group, func() versioncmd.Deps {
		return versioncmd.Deps{Build: buildInfo, Extensions: verifiedExtensions}
	})
	command.Provide(extensioncmd.Group, extensionDeps)
	command.Provide(xbuildcmd.Group, func() xbuildcmd.Deps {
		return xbuildcmd.Deps{
			FS:      appFs,
			Run:     xbuildcmd.Run,
			RunBare: xbuildcmd.RunBare,
			Get:     download,
			Verify: func(ctx context.Context, version string, name string, data []byte) error {
				return cluster.Verify(ctx, download, trustedRoot, version, name, data)
			},
			Getenv:    os.Getenv,
			Version:   releaseVersion(),
			FIPS:      buildFIPS(),
			BuildInfo: buildinfo.Read,
			Sign:      signBuild,
			Tracer:    startTracer,
		}
	})

	// The commands written by hand for a local group are added here, before
	// the attach: an init of a later file runs after it, and its commands
	// are in no tree. wiring.Check stops osapi on such a command.
	command.AddCommands(agentprivileged.Group, agentPrivilegedServeCmd, agentPrivilegedRunCmd,
		agentPrivilegedMigrateCmd)
	wiring.Check(command.CheckAttached)

	if err := command.AttachLocal(rootCmd, command.Deps{
		JSON:      func() bool { return jsonOutput },
		Error:     cli.HandleError,
		PrintJSON: cli.PrintJSON,
		Print:     cli.Printer{},
		// These are written by hand, and their inits run after this one: a
		// group goes Under them.
	}, natsCmd, agentCmd, controllerCmd, dslCmd, pkiCmd); err != nil {
		// Execute stops with it, as osapi is built wrong.
		wiring.Report(err)
	}
}

// tokenConfig is the config that the token and role groups read.
type tokenConfig struct{}

// SigningKeys are controller.api.security.signing_keys of the config that
// osapi read at startup.
func (tokenConfig) SigningKeys(
	ctx context.Context,
) (authtoken.Keys, error) {
	if err := resolveReferences(ctx, "controller.api.security.signing_keys"); err != nil {
		return nil, err
	}
	if err := config.EnsureSigningKey(&appConfig); err != nil {
		return nil, err
	}

	return appConfig.Controller.API.Security.Keys(), nil
}

// CustomRoles are the roles of the config file, read here: role list
// needs no config file, so osapi does not read one at startup for it.
func (tokenConfig) CustomRoles() (authtoken.CustomRoles, error) {
	var c config.Config
	if _, err := config.Read(viper.New(), viper.GetString("osapiFile"), &c); err != nil {
		return nil, err
	}
	out := make(authtoken.CustomRoles, len(c.Controller.API.Security.Roles))
	for name, r := range c.Controller.API.Security.Roles {
		out[name] = r.Permissions
	}

	return out, nil
}

// The slugs of the DSL pages, which the parts of the reference name as
// their groups.
const (
	dslBehavior   = "behavior"
	dslChain      = "chain"
	dslEndpoint   = "endpoint"
	dslReconciler = "reconciler"
	dslCommand    = "command"
	dslSink       = "sink"
	dslVault      = "vault"
	dslMigration  = "migration"
)

// dslPages are the DSLs of the binary as pages of the docs site, each from the
// spec that its spec get command prints. osapi dsl docs generate writes
// them.
func dslPages() []clidocs.DSL {
	return []clidocs.DSL{
		{
			Slug:     dslBehavior,
			Title:    "Behavior DSL",
			Position: 2,
			Intro: "Each part of a behavior definition: what it makes osapi do, and when to use it. " +
				"`osapi dsl behavior spec get` prints the same list from this build. " +
				"[Building a behavior](../behaviors.md) tells how to write one.",
			Spec: sdktypes.Append(collectors.Append(behavior.CurrentSpec())),
		},
		{
			Slug: dslChain, Title: "Chains", Position: 3,
			Intro: "How a behavior builds on others and calls them on the same host, what occurs " +
				"when a step fails, and the behaviors of this build that others require. " +
				"`osapi dsl chain spec get` prints the same list.",
			Spec: behavior.CurrentChainSpec(),
		},
		{
			Slug: dslEndpoint, Title: "Endpoint DSL", Position: 4,
			Intro: "Each part of an endpoint group: a route of the controller, its spec and its " +
				"commands. `osapi dsl endpoint spec get` prints the same list from this build. " +
				"[Building an endpoint](../endpoints.md) tells how to write one.",
			Spec: sdktypes.Append(endpoint.Spec),
		},
		{
			Slug: dslReconciler, Title: "Reconciler DSL", Position: 6,
			Intro: "Each part of a reconciler: a loop of the controller, of an agent or of the " +
				"NATS server that makes the observed state of osapi equal to a desired state. " +
				"`osapi dsl reconciler spec get` prints the same list from this build. [Building a " +
				"reconciler](../reconcilers.md) tells how to write one.",
			Spec: reconciler.Spec,
		},
		{
			Slug: dslCommand, Title: "Command DSL", Position: 5,
			Intro: "Each part of a local group: a command that runs in the CLI and calls no API. " +
				"`osapi dsl command spec get` prints the same list from this build. " +
				"[Building a command](../commands.md) tells how to write one.",
			Spec: sdktypes.Append(command.Spec),
		},
		{
			Slug: dslSink, Title: "Sink DSL", Position: 7,
			Intro: "Each part of a sink type of the audit log: a receiver that the controller " +
				"pushes each audit entry to, such as a webhook, a syslog server or an OTLP log " +
				"receiver. `osapi dsl sink spec get` prints the same list from this build, and " +
				"`osapi dsl sink get` describes the config block of each type. [Audit " +
				"logging](../../operate/secure/audit-logging.md) tells how to send the log to a sink.",
			Spec: sink.Spec,
		},
		{
			Slug: dslVault, Title: "Vault DSL", Position: 8,
			Intro: "Each part of a vault type: a backend that keeps the secrets of the fleet, " +
				"such as the built-in nats, HashiCorp Vault, a cloud secrets manager or " +
				"1Password. `osapi dsl vault spec get` prints the same list from this build, " +
				"and `osapi dsl vault get` describes the config block of each type. " +
				"[Secrets](../../operate/secure/secrets.md) tells how to use a vault.",
			Spec: vault.DSL,
		},
		{
			Slug: dslMigration, Title: "Migration DSL", Position: 9,
			Intro: "Each part of a migration of a release: a numbered step that moves a state of " +
				"a host from where one build keeps it to where the next build keeps it. `osapi " +
				"dsl migration spec get` prints the same list from this build, and `osapi dsl " +
				"migration list` lists the migrations of the build. [The migrations of a " +
				"release](../../operate/fleet.md#the-migrations-of-a-release) tells how the " +
				"install runs them.",
			Spec: migrationdsl.DSL,
		},
	}
}

// commandDSLDeps is what the commanddsl commands use, and the reference pages too.
func commandDSLDeps() commanddsl.Deps {
	return commanddsl.Deps{
		Root:       rootCmd,
		Dir:        ".",
		IsBehavior: func(name string) bool { return behavior.Lookup(name) != nil },
	}
}

// endpointDSLDeps is what the endpointdsl commands use, and the reference pages too.
func endpointDSLDeps() endpointdsl.Deps {
	return endpointdsl.Deps{
		Groups: endpoint.All,
		OpenAPI: func(g *endpoint.Group) (any, error) {
			return endpoint.OpenAPI(g)
		},
		Dir: ".",
	}
}

// behaviorDSLDeps is what the behaviordsl commands use, and the reference pages too.
func behaviorDSLDeps() behaviordsl.Deps {
	return behaviordsl.Deps{
		Behaviors: behavior.All,
		Validate: func() []behavior.Problem {
			return append(
				behavior.Validate(),
				securitypolicy.Problems(behavior.All(), collectors.List, install.AgentFiles)...,
			)
		},
		Keys: config.Keys,
		Spec: func() guide.Spec { return sdktypes.Append(collectors.Append(behavior.CurrentSpec())) },
		OpenAPI: func(b *behavior.Behavior) (any, error) {
			g := behavior.GroupOf(b)
			if g == nil {
				return nil, fmt.Errorf("%s has no endpoint group: run go generate", b.Name)
			}

			return endpoint.OpenAPI(g)
		},
		Platform: func() behavior.PlatformName { return behavior.PlatformName(family.Detect()) },
		Run:      verify.Binary(executable(), "-f", viper.GetString("osapiFile")),
		MachineID: func() (string, error) {
			id, err := identity.GetIdentity(osfs.New(), "")
			if err != nil {
				return "", err
			}

			return id.MachineID, nil
		},
		Records: func(ctx context.Context, since time.Time) ([]verify.Record, string) {
			return verify.Records(ctx, verify.Output, nil, os.Geteuid(), since)
		},
		Tracer: startTracer,
	}
}

// executable is the path of this binary, which verify runs its commands
// with, or the name that it ran as when the system does not give the path.
func executable() string {
	path, err := os.Executable()
	if err != nil {
		return os.Args[0]
	}

	return path
}

// reconcilerDSLDeps is what the reconcilerdsl commands use.
func reconcilerDSLDeps() reconcilerdsl.Deps {
	return reconcilerdsl.Deps{
		Reconcilers: reconciler.All,
		Validate:    reconciler.Validate,
		Spec:        func() guide.Spec { return reconciler.Spec },
		Dir:         ".",
	}
}

// sinkDSLDeps is what the sinkdsl commands use.
func sinkDSLDeps() sinkdsl.Deps {
	return sinkdsl.Deps{
		Types:    sink.Types,
		Keys:     config.SinkTypeKeys,
		Validate: sink.Validate,
		Spec:     func() guide.Spec { return sink.Spec },
	}
}

// migrationDSLDeps is what the migrationdsl commands use.
func migrationDSLDeps() migrationdsl.Deps {
	return migrationdsl.Deps{
		Migrations: migration.All,
		Retired:    migration.Retired,
		Sources:    extensions.Sources,
		Spec:       func() guide.Spec { return migrationdsl.DSL },
	}
}

// vaultDSLDeps is what the vaultdsl commands use.
func vaultDSLDeps() vaultdsl.Deps {
	return vaultdsl.Deps{
		Types:    vault.Types,
		Keys:     config.VaultTypeKeys,
		Validate: vault.Validate,
		Spec:     func() guide.Spec { return vault.DSL },
	}
}

// chainDeps is what the chain commands use, and the reference pages too.
func chainDeps() chain.Deps {
	return chain.Deps{
		Behaviors:   behavior.All,
		Runs:        behaviortest.Chains,
		Problems:    behavior.ChainProblems,
		RunProblems: behaviortest.ChainProblems,
		Spec:        behavior.CurrentChainSpec,
	}
}

// joinDeps is what osapi controller join token uses: the config, a
// connection to NATS as the controller makes it, and the time.
func joinDeps() join.Deps {
	return join.Deps{
		Config: appConfig,
		Now:    time.Now,
		Dial:   joinDial(appConfig),
		Audit:  localAudit,
	}
}

// joinDial connects to NATS as the controller of c does, for the store of
// the join tokens.
func joinDial(
	c config.Config,
) func(ctx context.Context) (jointoken.KV, func(), error) {
	return func(ctx context.Context) (jointoken.KV, func(), error) {
		opts, err := bus.ConnectionOptions(c.Controller.NATS, "osapi-join-token")
		if err != nil {
			return nil, nil, err
		}
		nc, err := bus.Dial(ctx, logger, opts)
		if err != nil {
			return nil, nil, err
		}

		return nc, func() { bus.Close(nc) }, nil
	}
}

// localAuditTimeout bounds the write of the audit entry of a local
// command. The ctx of a command has no deadline, and NATS can be down when
// the command runs, such as for osapi agent rescue: the command must not
// wait on a log that it cannot reach (osapi-io/osapi#1940).
const localAuditTimeout = 5 * time.Second

// localAudit writes e to the audit log of the controller, with the config
// that osapi read.
func localAudit(
	ctx context.Context,
	e audit.Entry,
) error {
	return audit.Local{
		Logger:     logger,
		Config:     appConfig,
		Controller: viper.InConfig("controller"),
		Timeout:    localAuditTimeout,
	}.Write(ctx, e)
}

// pkiKeyDeps is what osapi pki key uses: the file system, the config, the
// identity of this machine, a connection to NATS as the controller makes
// it, for the rotation of a vault key, and the unit of NATS, the free space
// and the copy of the store, for the rotation of the JetStream key. The file
// system has the owner of each file, which the copy gives the new store.
func pkiKeyDeps() pkikey.Deps {
	fs := osfs.New()

	return pkikey.Deps{
		Unit: func(ctx context.Context, action string) error {
			out, err := exec.New(logger, execTimeout()).
				RunCmd(ctx, "systemctl", []string{action, storekey.NATSUnit})
			if err != nil {
				return fmt.Errorf("systemctl %s %s: %w: %s", action, storekey.NATSUnit, err,
					strings.TrimSpace(out))
			}

			return nil
		},
		Free:        disk.New().Free,
		RotateStore: storekey.Rotate,
		Audit:       localAudit,
		FS:          fs,
		Config:      appConfig,
		Identity: func() (*identity.Identity, error) {
			return identity.GetIdentity(fs, appConfig.Agent.Hostname)
		},
		RotateAgent: func(ctx context.Context) (string, error) {
			return agent.RotateKey(ctx, logger, fs, appConfig)
		},
		Dial: func(ctx context.Context) (natsvault.KV, func(), error) {
			n := appConfig.Controller.NATS
			opts, err := bus.ConnectionOptions(n, "osapi-vault-key")
			if err != nil {
				return nil, nil, err
			}
			nc, err := bus.Dial(ctx, logger, opts)
			if err != nil {
				return nil, nil, err
			}

			return nc, func() { bus.Close(nc) }, nil
		},
	}
}

// extensionDeps is what osapi extension uses, and osapi version for its
// list of the extensions.
func extensionDeps() extensioncmd.Deps {
	return extensioncmd.Deps{
		FS:                appFs,
		Run:               xbuildcmd.Run,
		Tracer:            startTracer,
		Extensions:        verifiedExtensions,
		CollectorSpecs:    collectors.Extensions,
		CollectorProblems: collectors.ExtensionProblems,
		CreateCollector:   collectors.Create,
		Version:           releaseVersion,
	}
}

// verifiedExtensions are the extensions of this binary, each with what the
// Go checksum database says of its hash.
func verifiedExtensions(
	ctx context.Context,
) []types.Extension {
	return extensions.Verify(ctx, extensions.List())
}

// sdkDeps is what osapi sdk reads: the SDK of this binary.
func sdkDeps() sdk.Deps {
	return sdk.Deps{
		Types:    types.All,
		Services: sdkclient.Services,
		Packages: extension.Packages,
		Runtime:  extension.Runtime,
		Structs:  validatedStructs,
	}
}

// validatedStructs are the config and the input of each method of a local
// command, an endpoint group and a behavior of this binary: the structs whose
// validate tags osapi sdk validate reads.
func validatedStructs() []reflect.Type {
	out := []reflect.Type{reflect.TypeFor[config.Config]()}
	for _, g := range command.All() {
		for _, m := range g.Methods {
			out = append(out, m.In)
		}
	}
	for _, g := range endpoint.All() {
		for _, m := range g.Methods {
			out = append(out, m.In)
		}
	}
	for _, b := range behavior.All() {
		for _, m := range b.Methods {
			out = append(out, m.In)
		}
	}

	return out
}
