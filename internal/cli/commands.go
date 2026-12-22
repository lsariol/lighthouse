package cli

import (
	"context"
	"fmt"
	"strings"
)

// command is one CLI command; run gets the full arguments, args[0] included.
type command struct {
	names []string

	group    string
	synopsis string
	summary  string

	usages   []usage
	flags    []flag
	examples []example

	run func(c *CLI, ctx context.Context, args []string) error

	complete func(c *CLI) []string
}

// usage is one way to call a command, e.g. "deploy <name>", and what it does.
type usage struct {
	form string
	help string
}

// flag is an option a command takes, e.g. "--yes".
type flag struct {
	name string
	help string
}

// example is a command line and a short note on what it does.
type example struct {
	line string
	note string
}

// usageError is returned when a command is called with the wrong arguments.
type usageError struct {
	reason string
	form   string
}

func (e usageError) Error() string {
	if e.reason == "" {
		return "Usage: " + e.form
	}
	return e.reason + " Usage: " + e.form
}

// Command groups, in the order `help` shows them.
const (
	groupProjects   = "Projects"
	groupDeploying  = "Deploying"
	groupContainers = "Containers"
	groupLighthouse = "Lighthouse"
)

var groupOrder = []string{groupProjects, groupDeploying, groupContainers, groupLighthouse}

// commandTable lists every command.
func commandTable(embedded bool) []command {
	exit := usage{"exit", "Leave the shell. Lighthouse keeps running and deploying."}
	exitSummary := "Leave the shell (Lighthouse keeps running)"
	if embedded {
		exit = usage{"exit", "Stop Lighthouse (this process), like Ctrl+C."}
		exitSummary = "Stop Lighthouse"
	}

	yes := flag{"--yes, -y", "Don't ask for confirmation (for scripts)."}
	names := (*CLI).projectNames
	namesOrAll := (*CLI).projectNamesOrAll
	targets := (*CLI).projectTargets
	targetsOrAll := (*CLI).projectTargetsOrAll

	return []command{
		{
			names:    []string{"list", "ls", "l"},
			group:    groupProjects,
			summary:  "Watched projects and their last deploy",
			synopsis: "[--all]",
			usages: []usage{
				{"list", "List every watched project, newest deploy first: what Lighthouse does with it (deploys tags or commits, or only publishes Releases), the version it runs or last published (or the commit), and when; then any problems."},
				{"list --all", "Also each project's repository and last check."},
			},
			flags:    []flag{{"--all, -a", "Show the repository and last check too."}},
			examples: []example{{"list", "everything Lighthouse watches"}, {"list -a", "with repositories"}},
			run:      (*CLI).list,
		},
		{
			names:    []string{"add"},
			group:    groupProjects,
			synopsis: "<url> [--publish-only]",
			summary:  "Start watching a GitHub repository",
			usages: []usage{
				{"add <url>", "Watch a repository's main branch, named after the repository. Its first deploy happens on the next check. The repository must follow the project rules: \"help setup\"."},
				{"add <url> --name <name>", "Use another name, when the repository's name is taken. On a terminal, add asks for one instead."},
				{"add <url> --publish-only", "Only publish a GitHub Release for each new version tag on main, never deploy: for a library or anything Lighthouse doesn't run. No compose file needed. Tags already there are left as they are."},
			},
			flags: []flag{
				{"--name <name>", "The project's name. Letters, digits, - and _, up to 64."},
				{"--publish-only", "Publish its Releases, never deploy it. Can't be changed later (remove and add it again)."},
			},
			examples: []example{
				{"add https://github.com/LSariol/plop", "watched as plop"},
				{"add https://github.com/x/plop --name plop-x", "a second plop"},
				{"add https://github.com/LSariol/CoveClient --publish-only", "a Go library: Releases only"},
			},
			run: (*CLI).add,
		},
		{
			names:    []string{"remove", "rm"},
			group:    groupProjects,
			synopsis: "<name>",
			summary:  "Stop watching a project",
			usages: []usage{
				{"remove <name>", "Stop watching a project, and stop and remove its containers (docker compose down). Asks first. Its data and images stay."},
				{"remove <name> --keep", "Stop watching it, but leave its containers running, untracked."},
			},
			flags: []flag{
				{"--keep", "Leave its containers running."},
				yes,
			},
			examples: []example{
				{"remove plop", "asks first; plop goes offline"},
				{"remove plop --keep --yes", "stop watching, keep it running"},
			},
			run:      (*CLI).remove,
			complete: names,
		},
		{
			names:    []string{"rename"},
			group:    groupProjects,
			synopsis: "<name> <new-name>",
			summary:  "Change a project's name in Lighthouse",
			usages: []usage{
				{"rename <name> <new-name>", "Change the name Lighthouse uses for a project. Its repository and containers are unchanged."},
			},
			examples: []example{{"rename landing personalWebsite", "a clearer name"}},
			run:      (*CLI).rename,
			complete: names,
		},
		{
			names:    []string{"set-url"},
			group:    groupProjects,
			synopsis: "<name> <url>",
			summary:  "Point a project at another repository",
			usages: []usage{
				{"set-url <name> <url>", "Watch a different repository under the same name, e.g. after renaming it on GitHub. It deploys on the next check."},
			},
			examples: []example{{"set-url plop https://github.com/LSariol/plop-web", "after a rename on GitHub"}},
			run:      (*CLI).setURL,
			complete: names,
		},
		{
			names:    []string{"deploy", "rebuild"},
			group:    groupDeploying,
			synopsis: "<name|all> [tag|commit]",
			summary:  "Deploy the latest commit or release now",
			usages: []usage{
				{"deploy <name>", "Build and start a project's latest commit (or, for a project that deploys releases, its newest release) now, even if it's already deployed or broken. Every container is replaced with a new one, even if nothing changed. The running version keeps serving until the new one is built; if the new one doesn't come up, the old one is put back. Waits until it's done. A stopped project is started again."},
				{"deploy <name> <tag|commit>", "Deploy a tag or a commit (its full or short SHA), such as an older one to go back to. Checks won't redeploy what you went back from; a newer commit or release, or \"deploy <name>\", will."},
				{"deploy all", "Deploy every project, one after another. Asks first."},
			},
			flags: []flag{{"--yes, -y", "deploy all: don't ask for confirmation."}},
			examples: []example{
				{"deploy plop", "redeploy after changing one of its secrets"},
				{"deploy cove v1.0.0", "go back to Cove v1.0.0"},
				{"deploy plop 3f2a9c1", "go back to an older commit"},
				{"deploy all --yes", "everything, no question"},
			},
			run:      (*CLI).deploy,
			complete: namesOrAll,
		},
		{
			names:    []string{"rollback"},
			group:    groupDeploying,
			synopsis: "<name>",
			summary:  "Go back to what ran before",
			usages: []usage{
				{"rollback <name>", "Deploy the version that ran before the current one (the newest earlier successful deploy), for a version that came up healthy but turned out wrong. Usually quick: its image and files are kept. Checks won't redeploy what you went back from; a newer commit or release, or \"deploy <name>\", will."},
			},
			examples: []example{{"rollback plop", "the last deploy broke something"}},
			run:      (*CLI).rollback,
			complete: names,
		},
		{
			names:    []string{"retry"},
			group:    groupDeploying,
			synopsis: "<name>",
			summary:  "Clear a broken project and deploy it again",
			usages: []usage{
				{"retry <name>", "A project whose latest commit failed 3 times is broken: Lighthouse waits for a new commit. retry clears that and deploys it now, e.g. after fixing a secret in Cove."},
			},
			examples: []example{{"retry plop", "after creating the missing secret"}},
			run:      (*CLI).retry,
			complete: names,
		},
		{
			names:    []string{"history"},
			group:    groupDeploying,
			synopsis: "<name> [count]",
			summary:  "A project's recent deploys and how they went",
			usages: []usage{
				{"history <name> [count]", "List a project's most recent deploys (10 unless given, up to 100), newest first: when, what started it, the result and the step that failed, the commit, how long it took, and the error."},
			},
			examples: []example{
				{"history plop", "the last 10"},
				{"history plop 50", "the last 50"},
			},
			run:      (*CLI).history,
			complete: names,
		},
		{
			names:    []string{"releases"},
			group:    groupDeploying,
			synopsis: "<name> [tag]",
			summary:  "Version tags and their GitHub Releases",
			usages: []usage{
				{"releases <name>", "List a project's version tags, newest first, and what Lighthouse made of each: known (there before tracking, a pre-release, or deployed by hand), waiting (not on main yet), ready (deploys next), pending (deployed; its GitHub Release is due), published, failed, superseded (never deployed: a newer one was) or moved (the tag changed)."},
				{"releases <name> <tag>", "Show what a tag's GitHub Release will say: its CHANGELOG.md section at that commit, under a dated heading. Warns when the section or its date is missing."},
			},
			examples: []example{
				{"releases cove", "every tag and its status"},
				{"releases cove v1.2.0", "check the Release text before it's published"},
			},
			run:      (*CLI).releases,
			complete: names,
		},
		{
			names:    []string{"publish"},
			group:    groupDeploying,
			synopsis: "<name> <tag> [--yes]",
			summary:  "Publish a GitHub Release for an old tag",
			usages: []usage{
				{"publish <name> <tag> [--date YYYY-MM-DD] [--notes-from <ref>] [--yes]", "Publish a GitHub Release for an existing tag now, without deploying it: for versions from before Lighthouse published Releases, or one that was deployed by hand. Asks first. It's marked as not verified by a deploy, and never takes \"latest\" from a newer version. A failed attempt is tried again later."},
			},
			flags: []flag{
				{"--date YYYY-MM-DD", "The date in the Release's heading, over the CHANGELOG's (keep an old version's own date)."},
				{"--notes-from <ref>", "Read CHANGELOG.md at this branch or commit instead of at the tag (a CHANGELOG written later)."},
				yes,
			},
			examples: []example{
				{"publish cove v1.0.0", "the version that ran before Releases were published"},
				{"publish crossframe v1.0.0 --date 2025-03-01 --notes-from main", "an old version, with its own date"},
			},
			run:      (*CLI).publish,
			complete: names,
		},
		{
			names:    []string{"report"},
			group:    groupDeploying,
			synopsis: "<name> [n]",
			summary:  "One deploy in detail: each step and its output",
			usages: []usage{
				{"report <name> [n]", "Show a deploy step by step, with each step's output (secret values hidden): the latest unless n is given (2 is the one before, as in history)."},
			},
			examples: []example{
				{"report plop", "why did the last deploy fail?"},
				{"report plop 2", "the one before"},
			},
			run:      (*CLI).report,
			complete: names,
		},
		{
			names:    []string{"check"},
			group:    groupDeploying,
			synopsis: "<name> [<tag or commit>]",
			summary:  "Run the deploy's checks without deploying",
			usages: []usage{
				{"check <name>", "Download what a deploy would take (the newest release, or the newest commit for a project that deploys its branch) and run it through the deploy rules and its Dockerfile's test stage, without deploying it or recording it. A project that deploys releases but has none yet is checked at its newest commit, so its first release can be checked before it's tagged. Exits non-zero if a deploy would be refused. The rules: \"help rules\"."},
				{"check <name> <tag or commit>", "Check that release (v1.2.3) or commit (7 to 40 hex characters) instead."},
			},
			examples: []example{
				{"check plop", "would plop's latest commit deploy?"},
				{"check blackbox", "before tagging its first release"},
				{"check plop v1.4.0", "one release"},
			},
			run:      (*CLI).check,
			complete: names,
		},
		{
			names:    []string{"scan"},
			group:    groupDeploying,
			summary:  "Check every project for new commits now",
			usages:   []usage{{"scan", "Check GitHub for every project now instead of waiting, and deploy any with a new commit. Waits until it's done."}},
			examples: []example{{"scan", "after pushing, to deploy right away"}},
			run:      (*CLI).scan,
		},
		{
			names:    []string{"pause"},
			group:    groupDeploying,
			synopsis: "[all]",
			summary:  "Stop automatic deploys",
			usages: []usage{
				{"pause [all]", "Stop all automatic work, for every project: no checks of GitHub, and the reconcile loop doesn't bring anything back. \"deploy\", \"rollback\" and \"scan\" still work. Lasts until \"resume\", a restart of Lighthouse, or a self-update."},
			},
			run: (*CLI).pause,
		},
		{
			names:    []string{"resume"},
			group:    groupDeploying,
			synopsis: "[all]",
			summary:  "Start automatic deploys again",
			usages:   []usage{{"resume [all]", "Start checking GitHub again on the usual schedule, and the reconcile loop."}},
			run:      (*CLI).resume,
		},
		{
			names:    []string{"start"},
			group:    groupContainers,
			synopsis: "<name[:service]|all>",
			summary:  "Start a project's containers",
			usages: []usage{
				{"start <name>", "Start every container of a project (the version already built)."},
				{"start <name>:<service>", "Start one service's container."},
				{"start all", "Start every project's containers."},
			},
			examples: []example{
				{"start plop", "bring it back after \"stop\""},
				{"start personalWebsite:bot", "just the bot"},
			},
			run:      (*CLI).start,
			complete: targetsOrAll,
		},
		{
			names:    []string{"stop"},
			group:    groupContainers,
			synopsis: "<name[:service]|all>",
			summary:  "Stop a project's containers",
			usages: []usage{
				{"stop <name>", "Stop every container of a project. It stays down on purpose: new commits aren't deployed and Lighthouse doesn't bring it back, until it's started or deployed again. Asks first."},
				{"stop <name>:<service>", "Stop one service's container. It stays down on purpose until it's started, or the project is deployed again: a deploy starts every service. Asks first."},
				{"stop all", "Stop every project's containers. Asks first."},
			},
			flags: []flag{yes},
			examples: []example{
				{"stop plop", "asks first"},
				{"stop personalWebsite:bot --yes", "just the bot, no question"},
			},
			run:      (*CLI).stop,
			complete: targetsOrAll,
		},
		{
			names:    []string{"restart"},
			group:    groupContainers,
			synopsis: "<name[:service]|all>",
			summary:  "Restart a project's containers",
			usages: []usage{
				{"restart <name>", "Restart every container of a project (the version already built). For a new commit or changed secrets, use \"deploy\"."},
				{"restart <name>:<service>", "Restart one service's container."},
				{"restart all", "Restart every project's containers. Asks first."},
			},
			flags: []flag{{"--yes, -y", "restart all: don't ask for confirmation."}},
			examples: []example{
				{"restart plop", "a quick restart"},
				{"restart personalWebsite:web", "just the web service"},
			},
			run:      (*CLI).restart,
			complete: targetsOrAll,
		},
		{
			names:    []string{"logs"},
			group:    groupContainers,
			synopsis: "<name[:service]> [lines]",
			summary:  "A project's recent output",
			usages: []usage{
				{"logs <name> [lines]", "Show the last lines of each of a project's containers (50 unless given, up to 10000)."},
				{"logs <name>:<service> [lines]", "Show one service's last lines."},
			},
			examples: []example{
				{"logs plop", "the last 50 lines"},
				{"logs personalWebsite:bot 500", "the bot's last 500"},
			},
			run:      (*CLI).logs,
			complete: targets,
		},
		{
			names:   []string{"status"},
			group:   groupLighthouse,
			summary: "Is everything healthy?",
			usages: []usage{
				{"status", "Show Lighthouse's health (version, startup, Cove, GitHub token, database, automatic deploys) and every project's services, their state and health, and its last check. Exits non-zero if something needs attention."},
			},
			run: (*CLI).status,
		},
		{
			names:    []string{"help", "h"},
			group:    groupLighthouse,
			synopsis: "[command|guide]",
			summary:  "This overview, one command, or a guide",
			usages: []usage{
				{"help", "List every command."},
				{"help <command>", "Show one command in detail, with examples."},
				{"help setup", "What a repository needs before Lighthouse can deploy it."},
				{"help failed", "What to do when a deploy fails."},
			},
			examples: []example{{"help deploy", "everything about deploy"}},
			run:      (*CLI).help,
			complete: (*CLI).helpTopics,
		},
		{
			names:   []string{"exit", "quit"},
			group:   groupLighthouse,
			summary: exitSummary,
			usages:  []usage{exit},
			run:     (*CLI).exit,
		},
	}
}

// guides are the step-by-step help topics: `help setup`, `help failed`.
var guides = []struct {
	name, summary, text string
}{
	{"setup", "What a repository needs to be deployed", setupGuide},
	{"failed", "What to do when a deploy fails", failedGuide},
	{"rules", "What a deploy refuses, and how to allow it", rulesGuide},
}

const setupGuide = `Getting a repository ready for Lighthouse (e.g. "plop")

1. A compose file at the top of the repository (docker-compose.yml or
   compose.yaml). Lighthouse runs every service in it.
     name: plop                  the compose project; the repository's
                                 name (lowercase) if there's none
     networks: [spark]           external; to reach Cove, sparkdb, others
   Give anything on spark a name no other project uses (a container_name,
   or a network alias such as plop-web): names on a shared network
   answer for every container that has them.
   Data that must survive a deploy goes in /srv/server/storage/plop/...
   (the compose project's folder) or a named volume, never ./folder.

2. Secrets as ${KEY} placeholders, named PROJECT_PLATFORM_TYPE, where
   PROJECT is the compose project (PLOP_...) or SHARED for shared keys:
     environment:
       - DATABASE_URL=${PLOP_DATABASE_URL}
       - LOG_LEVEL=info          plain settings are written out
   Create each key in Cove first ("create PLOP_DATABASE_URL ..." in the
   Cove shell). A ${KEY} without a default is fetched from Cove, and a
   missing key fails the deploy; one with a default isn't fetched.

3. A healthcheck in the compose file for anything that serves: Lighthouse
   waits until it's healthy, and puts the old version back if it isn't.
   Without one, a service only has to stay up for 10 seconds.
   A service reached from outside also carries its public address, as
   a full https:// URL:
     labels:
       com.mobasity.public-url: https://plop.mobasity.com

4. Deploy from version tags, in the compose file:
     x-lighthouse:
       deploy: releases          only version tags (v1.2.3) deploy
       tier: infra               optional: data, infra or app, the
                                 order of deploys
       backup: postgres          optional: dump the database before
                                 each deploy
   Moving a running project over? Push a baseline tag on the default
   branch first: a tag that already exists is never deployed.

5. Optional: tests. A Dockerfile stage named test (FROM ... AS test) is
   built before every deploy, without secrets; if it fails, nothing is
   deployed.

6. Add it. It's named after the repository (lowercase):
     add https://github.com/LSariol/plop
     check plop                  would it deploy? (nothing is changed)
   Lighthouse deploys the newest version tag on the default branch
   within a check, or its latest commit without deploy: releases.
   "status" shows each service; "logs plop:web" one service's output.

What a deploy refuses: "help rules".

More, with an example: "Add a project" in the README of Lighthouse's
repository.`

const rulesGuide = `What a deploy refuses

Before anything is built, the compose file is checked. These stop a
deploy (the ID in brackets is what an exception names):

  privileged: true, cap_add, devices       [privileged] [cap_add:NET_ADMIN]
  network_mode/pid/ipc/uts/userns/cgroup:  [pid:host] [network_mode:host]
    host, or another container's
  security_opt that turns a protection     [security_opt:seccomp=unconfined]
    off
  host paths outside the repository and    [mount:/var/run/docker.sock:rw]
    /srv/server/storage/<compose project>/ [mount:/proc/1/net/dev:ro]
                                           [file:/etc/shadow] [link:...]
  another project's volume or network      [volume:cove_data] [network:x]
  a Cove key that isn't <PROJECT>_* or     [secret:BOTSUITE_COVE_TOKEN]
    SHARED_*
  a name on spark another project's        [name:web]
    container already has
  a public-address label that isn't a      [label:com.mobasity.public-url]
    full https:// URL

A port published on every interface is only a warning.

Allowing something (one service at a time):
1. Add an exception to policy.json in Lighthouse's repository:
     {"project": "sonar", "service": "sonar-agent",
      "allow": ["mount:/proc/1/net/dev:ro"],
      "reason": "the host's network counters"}
   project is the compose project and service the one service it's for.
   A host mount ends in :ro (allowed read-only only) or :rw (either way);
   a socket is always :rw, since read-only doesn't stop requests to it.
   An ID ending in * allows every ID that starts with what comes before
   it. Another project's volume or network is never allowed.
2. Commit it, and deploy Lighthouse.
3. "check <name>" shows the finding as allowed; "retry <name>" deploys.`

const failedGuide = `When a deploy fails

1. Nothing went down: the running version keeps serving until the new one
   is built, and if the new one doesn't come up healthy, the old one is put
   back ("rolled back" in history).

2. See why: "report <name>" shows each step of the last deploy with its
   output; "history <name>" lists the recent ones.

3. What Lighthouse does next:
     a problem with GitHub, Cove or the network: tries again next check
     a problem with the commit itself: tries again, and after 3 failures
     of the same commit the project is broken: no more tries until a new
     commit arrives, or "retry <name>"

4. Common causes:
     missing: KEY             the secret isn't in Cove, or its name changed
     forbidden_key            Lighthouse's Cove token can't read the key
     build failed             the Dockerfile has an error ("report" shows it)
     unhealthy / stopped      the new version doesn't start properly
     breaks the deploy rules  "report" lists each; see "help rules"
     tests failed             the Dockerfile's test stage failed
     belongs to <project>     two compose files use the same name:
     GitHub: 401              Lighthouse's GitHub token expired or was revoked

5. Fix it and push (it deploys on the next check), or, for a fix outside
   the repository such as a secret in Cove: "retry <name>".

6. A version that came up healthy but is wrong: "rollback <name>" goes
   back to what ran before, and checks won't redeploy it.`

// help shows the overview, one command in detail, or a guide.
func (c *CLI) help(ctx context.Context, args []string) error {
	switch len(args) {
	case 1:
		out(c.overview())
		return nil
	case 2:
		topic := strings.ToLower(args[1])
		for _, g := range guides {
			if g.name == topic {
				out(g.text)
				return nil
			}
		}
		cmd, ok := c.byName[topic]
		if !ok {
			return usageError{reason: fmt.Sprintf("Unknown command or guide %q.", args[1]), form: "help [command|setup|failed|rules]"}
		}
		out(commandHelp(*cmd))
		return nil
	default:
		return usageError{form: "help [command|setup|failed|rules]"}
	}
}

// overview lists every command on one line, by group, then the guides.
func (c *CLI) overview() string {
	var b strings.Builder

	type line struct{ left, right string }
	var groups [][]line
	width := 0
	for _, group := range groupOrder {
		var lines []line
		for _, cmd := range c.commands {
			if cmd.group != group {
				continue
			}
			left := strings.TrimSpace(cmd.names[0] + " " + cmd.synopsis)
			lines = append(lines, line{left, cmd.summary})
			width = max(width, len(left))
		}
		groups = append(groups, lines)
	}
	for _, g := range guides {
		width = max(width, len("help "+g.name))
	}

	for i, group := range groupOrder {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(group + ":\n")
		for _, l := range groups[i] {
			fmt.Fprintf(&b, "  %-*s  %s\n", width, l.left, l.right)
		}
	}

	b.WriteString("\nGuides:\n")
	for _, g := range guides {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, "help "+g.name, g.summary)
	}

	b.WriteString("\nType \"help <command>\" for details and examples, e.g. \"help deploy\".")
	return b.String()
}

// helpWidth is the widest line help text wraps to.
const helpWidth = 80

// commandHelp is `help <command>`: a header, then usage, flags and examples.
func commandHelp(cmd command) string {
	var b strings.Builder

	header := cmd.names[0]
	if len(cmd.names) > 1 {
		header += " (" + strings.Join(cmd.names[1:], ", ") + ")"
	}
	b.WriteString(header + ": " + cmd.summary + "\n")

	var usages, flags, examples [][2]string
	for _, u := range cmd.usages {
		usages = append(usages, [2]string{u.form, u.help})
	}
	for _, f := range cmd.flags {
		flags = append(flags, [2]string{f.name, f.help})
	}
	for _, e := range cmd.examples {
		examples = append(examples, [2]string{e.line, e.note})
	}

	width := columnWidth(append(append([][2]string{}, usages...), flags...), 30)
	b.WriteString("\nUsage:\n" + columns(usages, width))
	if len(flags) > 0 {
		b.WriteString("\nFlags:\n" + columns(flags, width))
	}
	if len(examples) > 0 {
		b.WriteString("\nExamples:\n" + columns(examples, columnWidth(examples, 46)))
	}
	return strings.TrimRight(b.String(), "\n")
}

// columnWidth is the left column's width: the longest left side up to maxLeft.
func columnWidth(rows [][2]string, maxLeft int) int {
	width := 0
	for _, r := range rows {
		if len(r[0]) <= maxLeft {
			width = max(width, len(r[0]))
		}
	}
	return width
}

// columns lays out rows in two columns, the right one wrapped to helpWidth.
func columns(rows [][2]string, width int) string {
	col := 2 + width + 3
	pad := strings.Repeat(" ", col)

	var b strings.Builder
	for _, r := range rows {
		lines := wrap(r[1], helpWidth-col)
		if len(r[0]) > width {
			b.WriteString("  " + r[0] + "\n")
			for _, l := range lines {
				b.WriteString(pad + l + "\n")
			}
			continue
		}
		for i, l := range lines {
			left := ""
			if i == 0 {
				left = r[0]
			}
			fmt.Fprintf(&b, "  %-*s   %s\n", width, left, l)
		}
	}
	return b.String()
}

// wrap splits text into lines of at most width characters, at spaces.
func wrap(text string, width int) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		switch {
		case line == "":
			line = word
		case len(line)+1+len(word) <= width:
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
	}
	return append(lines, line)
}

// helpTopics completes `help <Tab>`: command names and guides.
func (c *CLI) helpTopics() []string {
	topics := c.commandNames()
	for _, g := range guides {
		topics = append(topics, g.name)
	}
	return topics
}

func (c *CLI) exit(ctx context.Context, args []string) error {
	if c.leave != nil {
		c.leave()
	}
	return nil
}
