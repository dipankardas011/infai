package memory

/**
 * how to run this: go test ./pkg/agent/memory -run TestPastGuidanceWeights -v
 */

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/dipankardas011/infai/pkg/agent/store"
)

// Reports of the same group are about the same thing.
type groupedReport struct{ group, text string }

// guidanceWeights are a, b and c of
//
//	P(match) = 1 / (1 + e^-(a + b·cosine + c·keyword))
type guidanceWeights [3]float64

// reportPair is one new report against one old one. features are the values
// that a, b and c are multiplied with: 1, cosine, keyword.
type reportPair struct {
	features [3]float64
	match    float64 // 1 when both reports are about the same thing, else 0
}

// TestPastGuidanceWeights prints a, b and c for the constants in past_guidance.go:
//
//	go test ./pkg/agent/memory -run TestPastGuidanceWeights -v
func TestPastGuidanceWeights(t *testing.T) {
	useModelCopy(t)
	weights := fitGuidanceWeights(labelledPairs(t))
	t.Logf("a (intercept) = %.2f", weights[0])
	t.Logf("b (cosine)    = %.2f", weights[1])
	t.Logf("c (keyword)   = %.2f", weights[2])
}

// useModelCopy works on a copy because go-potion may rewrite the model's header.
func useModelCopy(t *testing.T) {
	t.Helper()
	root, err := store.Root()
	if err != nil {
		t.Fatal(err)
	}
	installed := filepath.Join(root, modelHome)
	for _, file := range []string{"model.safetensors", "tokenizer.json"} {
		if _, err := os.Stat(filepath.Join(installed, string(modelKind), file)); err != nil {
			t.Skipf("needs the model that infaiw downloads at startup: %v", err)
		}
	}

	home := t.TempDir()
	if err := os.CopyFS(home, os.DirFS(installed)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GO_POTION_HOME", home)
}

// labelledPairs scores every new report against every old one.
func labelledPairs(t *testing.T) []reportPair {
	t.Helper()
	texts := make([]string, len(pastReports))
	for i, past := range pastReports {
		texts[i] = past.text
	}

	var pairs []reportPair
	for _, report := range newReports {
		cosines, err := similarities(report.text, texts)
		if err != nil {
			t.Fatal(err)
		}
		keywords := keywordSimilarities(report.text, texts)

		for i, past := range pastReports {
			pair := reportPair{features: [3]float64{1, cosines[i], keywords[i]}}
			if report.group == past.group {
				pair.match = 1
			}
			pairs = append(pairs, pair)
		}
	}
	return pairs
}

// weightPenalty keeps b and c from growing without limit. a is free, because it
// only says how rare a match is.
const weightPenalty = 0.1

// fitGuidanceWeights is logistic regression: it looks for the weights with the
// lowest guidanceLoss. The loss is a bowl with one lowest point. Newton's method
// starts at 0, reads slope and curvature where it stands, and steps to where the
// bottom would be if the bowl were a parabola. A step that ends higher than it
// started went too far and is halved.
func fitGuidanceWeights(pairs []reportPair) guidanceWeights {
	const (
		maxSteps       = 50
		smallestStep   = 1e-6
		smallestChange = 1e-9
	)

	var weights guidanceWeights
	loss := guidanceLoss(pairs, weights)
	for range maxSteps {
		slope, curvature := slopeAndCurvature(pairs, weights)
		step := solve(curvature, slope)

		size := 1.0
		next := stepDown(weights, step, size)
		nextLoss := guidanceLoss(pairs, next)
		for nextLoss > loss {
			if size /= 2; size < smallestStep {
				return weights
			}
			next = stepDown(weights, step, size)
			nextLoss = guidanceLoss(pairs, next)
		}

		change := loss - nextLoss
		weights, loss = next, nextLoss
		if change < smallestChange {
			break
		}
	}
	return weights
}

func stepDown(weights guidanceWeights, step [3]float64, size float64) guidanceWeights {
	for i := range weights {
		weights[i] -= size * step[i]
	}
	return weights
}

// guidanceLoss is Σ over pairs of −ln(probability given to the right answer),
// plus weightPenalty/2 · (b² + c²). With z = a + b·cosine + c·keyword the term of
// one pair is ln(1 + e^z) − match·z.
func guidanceLoss(pairs []reportPair, weights guidanceWeights) float64 {
	loss := weightPenalty / 2 * (weights[1]*weights[1] + weights[2]*weights[2])
	for _, pair := range pairs {
		z := weigh(weights, pair)
		// max(z, 0) + ln(1 + e^-|z|) is ln(1 + e^z) without overflow.
		loss += max(z, 0) + math.Log1p(math.Exp(-math.Abs(z))) - pair.match*z
	}
	return loss
}

// slopeAndCurvature are the first and second derivatives of guidanceLoss.
func slopeAndCurvature(pairs []reportPair, weights guidanceWeights) (slope [3]float64, curvature [3][3]float64) {
	for i := 1; i < 3; i++ {
		slope[i] = weightPenalty * weights[i]
		curvature[i][i] = weightPenalty
	}
	for _, pair := range pairs {
		p := 1 / (1 + math.Exp(-weigh(weights, pair)))
		for i := range 3 {
			slope[i] += (p - pair.match) * pair.features[i]
			for j := range 3 {
				curvature[i][j] += p * (1 - p) * pair.features[i] * pair.features[j]
			}
		}
	}
	return slope, curvature
}

func weigh(weights guidanceWeights, pair reportPair) float64 {
	z := 0.0
	for i, weight := range weights {
		z += weight * pair.features[i]
	}
	return z
}

// solve returns x of matrix · x = right by Gauss-Jordan elimination.
func solve(matrix [3][3]float64, right [3]float64) [3]float64 {
	for i := range 3 {
		pivot := i
		for row := i + 1; row < 3; row++ {
			if math.Abs(matrix[row][i]) > math.Abs(matrix[pivot][i]) {
				pivot = row
			}
		}
		matrix[i], matrix[pivot] = matrix[pivot], matrix[i]
		right[i], right[pivot] = right[pivot], right[i]

		for row := range 3 {
			if row == i {
				continue
			}
			factor := matrix[row][i] / matrix[i][i]
			for column := range 3 {
				matrix[row][column] -= factor * matrix[i][column]
			}
			right[row] -= factor * right[i]
		}
	}
	for i := range 3 {
		right[i] /= matrix[i][i]
	}
	return right
}

var pastReports = []groupedReport{
	{"tui-1", "In a 14-row tmux pane the Allow and Deny buttons were pushed below the visible area, so the user approved blind. He wants the buttons pinned to the bottom and the command preview shortened instead."},
	{"tui-1", "The permission prompt crashed with a negative height when the window shrank to 6 lines. Its border and padding took 7 lines on their own, so the agent now drops the border below 10 lines."},
	{"tui-2", "Ctrl+O was picked to unfold a truncated bash result, because Ctrl+E already moves the cursor to the end of the line in the input box."},
	{"tui-2", "The user complained that pressing the expand key opened every collapsed result in the session at once. Only the most recent one should unfold, and a second press should fold it again."},
	{"tui-3", "Dim grey hints were unreadable on the user's Solarized Light profile, with a measured ratio of 2.1 to 1. He asked for at least 4.5 to 1 on both white and black backgrounds."},
	{"tui-3", "Background detection returned dark over SSH because the OSC 11 query timed out after 50 ms, so pale yellow warnings landed on a white screen. The user decided a manual palette setting must override detection."},
	{"tui-4", "Dragging the mouse over an earlier answer picked up the left gutter bars as well, and the pasted shell command failed. The user wants only the message characters to reach the clipboard."},
	{"tui-4", "Wrapped lines were copied with hard newlines in the middle of a URL. The cause was that the highlighted range was read from the rendered screen rows rather than from the original message source."},
	{"tui-5", "After pasting two screenshots the user could not tell them apart in the input box. He chose numbered chips such as Image 1 and Image 2 with the pixel size next to each."},
	{"tui-5", "Backspace removed just the closing bracket of an attachment placeholder, leaving broken text while the PNG was still sent. The placeholder must act as a single character that is deleted together with its picture."},
	{"memory-1", "A note about the billing repo's odd Makefile target showed up while the agent worked on an unrelated Go service. The user said facts about one codebase must stay with that codebase."},
	{"memory-1", "The user corrected the agent for saving his preference for British spelling under a single repository. Personal habits apply everywhere, so they belong in the global set."},
	{"memory-2", "Saving a 2,300 character lesson failed with a validation error, and the agent cut it mid-sentence to fit. The user would rather have it rewritten as a shorter statement than truncated."},
	{"memory-2", "The user set a cap of 500 characters per remembered entry, since longer ones crowded the prompt and were mostly background story. Details beyond that should go in a linked document."},
	{"memory-3", "Four entries all said to use pnpm instead of npm, each phrased a little differently. The user asked for them to be merged into one and for the agent to search before saving another."},
	{"memory-3", "Similarity matching missed a repeat because one version said never use mocks and the stored one said prefer real databases. The agent now updates the existing entry when both would lead to the same action."},
	{"memory-4", "The user trimmed the generated repository overview from three pages to its purpose, main entry points and build commands. He said a file listing is useless there because the agent can list files itself."},
	{"memory-4", "The overview loaded at session start still described a Redis queue that was removed in May. The user wants current architecture and open decisions in that summary, not history."},
	{"memory-5", "Power was lost during a write and the SQLite file holding the agent's memories reported a malformed disk image. Replaying the last good snapshot restored 212 of 214 entries."},
	{"memory-5", "On restart after a kill -9, a leftover lock file kept the agent from opening its remembered notes. The user agreed that a lock whose owner process is gone may be removed automatically, with a logged warning."},
	{"providers-1", "The client hit HTTP 429 and tried again immediately five times, which extended the block to a full minute. The user wants the Retry-After header honoured before any own delay is calculated."},
	{"providers-1", "Three parallel sub-agents were throttled together and all woke at the same second, so they were refused again. Adding random jitter to the exponential wait, capped at 30 seconds, resolved it."},
	{"providers-2", "A follow-up request to Anthropic was rejected because the signature of an earlier thinking block had been dropped when the session was saved. The block has to be persisted unchanged along with its signature."},
	{"providers-2", "The user decided that a model's chain of thought is kept in its own field of the session record, separate from the visible answer, so exports can leave it out."},
	{"providers-3", "The usage bar showed 61% while the API refused the prompt as too long. The local estimate had ignored tool definitions, which accounted for roughly 38,000 tokens."},
	{"providers-3", "Compaction was starting at a fixed 180,000 tokens even for a model that accepts only 128,000. The user asked for the threshold to be 80% of whatever maximum each model reports."},
	{"providers-4", "The user found his OpenAI secret in plain text inside config.toml and rejected that. Credentials should go to the system keyring, with an environment variable as the only fallback."},
	{"providers-4", "On a headless server no Secret Service was running, so saving the Gemini credential failed silently. It was agreed to write a separate file with mode 0600 there and tell the user its path."},
	{"providers-5", "OpenAI's strict mode refused the response format because additionalProperties was not set to false on a nested object. The agent now sets it at every level before sending the schema."},
	{"providers-5", "One model wrapped its reply in a Markdown code fence and the parser failed at the first character. The user prefers forcing a tool call with the wanted shape over stripping fences by hand."},
	{"ci-1", "Builds on the machine runner-03 died with no space left on device. Old Docker layers had taken 140 GB, and the user approved a nightly prune of images unused for three days."},
	{"ci-1", "The _work directory on the office build host had grown to 87 GB because checkouts of deleted branches were never cleaned. The user wants a job to refuse to start when less than 10 GB is free."},
	{"ci-2", "The release workflow did not start because the agent tagged 1.4.0 while the trigger expects a leading v. The user confirmed that every release tag has the form v1.4.0."},
	{"ci-2", "Removing a CLI flag had been planned as a patch release. According to the user, breaking changes raise the minor number while the project is below 1.0, and previews end in -rc.1."},
	{"ci-3", "TestSessionTimeout failed about once in twenty runs because it slept 100 ms and hoped the goroutine had finished. Replacing the sleep with a channel signal gave 500 clean runs."},
	{"ci-3", "The user refused to raise the deadline of an intermittently failing debounce test from 1 to 5 seconds. He asked for a fake clock so the result no longer depends on how busy the machine is."},
	{"ci-4", "A pull request was held up by golangci-lint reporting 43 missing comments on exported names. The user turned that check into a warning but kept errcheck as a required one."},
	{"ci-4", "The agent silenced an ESLint no-explicit-any error with a disable comment to get the branch accepted. The user objected: fix the type, and suppress a rule only with a written reason."},
	{"ci-5", "The darwin/arm64 binary could not be built on the Ubuntu runner since the SQLite driver needs cgo. Switching to a pure Go driver allowed all four targets to build with CGO_ENABLED=0."},
	{"ci-5", "An executable built on Fedora failed on Debian 11 with GLIBC_2.34 not found. The user chose static musl builds for Linux and a universal binary for Apple machines."},
	{"kubmin-1", "Comparing two services by joules per pod made the busier one look wasteful. The user settled on joules per 1,000 successful requests, so that traffic is taken into account."},
	{"kubmin-1", "For batch workloads there are no requests to divide by. The user decided that watt-hours per completed job should be the denominator there, and that the two kinds must never share one ranking."},
	{"kubmin-2", "Kepler's per-pod figures added up to 212 W while the wall meter showed 305 W. Fans and power supply losses are not visible to RAPL, so the user wants the gap shown as unattributed."},
	{"kubmin-2", "On Azure virtual machines Kepler had no hardware counters and fell back to its trained model. The user asked for those pod power numbers to be labelled as estimates, not measurements."},
	{"kubmin-3", "A warning about an idle machine was raised at 3 a.m. for a node that is only busy during office hours. The user wants CPU use to stay under 15% for 24 hours before anyone is notified."},
	{"kubmin-3", "The underused-node notification flagged a GPU worker because it looked at CPU alone. It was agreed to check memory and GPU as well, and to skip nodes that are cordoned."},
	{"kubmin-4", "The agent put an Apache 2.0 header on the recommendation engine. The user corrected this: the collector and Helm chart are public, while the engine stays proprietary."},
	{"kubmin-4", "Asked about the dashboards, the user said the basic Grafana ones go in the public repository. Multi-cluster reporting is a paid feature whose code must not be published."},
	{"kubmin-5", "The user chose Electricity Maps for grams of CO2 per kWh because it covers the Indian regional grids, which the UK's National Grid feed does not."},
	{"kubmin-5", "Emission figures dropped to zero when the WattTime token expired. The user prefers falling back to the yearly Ember average for the country, with a note saying which dataset was used."},
	{"ksctl-1", "The user put GCP on hold and wants AWS and Azure to behave the same first. Creating a cluster on Azure still ignored the region flag that already worked on AWS."},
	{"ksctl-1", "Provider-specific fields such as the AWS VPC id had leaked into the common cluster interface, which blocked adding Civo. They were moved behind each vendor's own driver."},
	{"ksctl-2", "The hero headline said revolutionary Kubernetes platform, and the user called it empty marketing. He replaced it with a plain sentence saying that ksctl creates and manages clusters from one CLI."},
	{"ksctl-2", "The user had the claim of 10x faster setup taken off the website because no benchmark supports it. The call-to-action button now reads Read the docs instead of Get started free."},
	{"ksctl-3", "Two teammates each had a different local JSON state file for the same cluster, and one of them deleted live nodes. The user made MongoDB the default for teams and kept local files for single users."},
	{"ksctl-3", "Keeping ksctl's records in a Kubernetes Secret failed once the document passed the 1 MiB limit. The agent proposed splitting it, but the user preferred an external database."},
	{"ksctl-4", "Going from 1.29 straight to 1.31 was refused by kubeadm. The user wants ksctl to step through each minor release and to finish the control plane before touching any worker."},
	{"ksctl-4", "A version bump hung for 40 minutes because a PodDisruptionBudget prevented the drain of the second node. The user asked for a preflight check that lists such blockers before the first node is changed."},
	{"ksctl-5", "Pending pods waited eleven minutes because the node pool only grew after three failed checks. The user reduced that to one check and set a ceiling of eight machines to limit cost."},
	{"ksctl-5", "The pool kept adding and removing the same machine every few minutes. The scale-down delay was only 60 seconds, and the user settled on ten minutes of low demand before a worker is taken away."},
	{"mariadb-1", "Replication on db-02 halted with error 1950 after someone ran an UPDATE directly on it, creating a transaction the primary did not have. The user wants read_only enforced on all secondaries."},
	{"mariadb-1", "The agent suggested skipping the offending event to get the SQL thread going again. The user insisted on comparing gtid_slave_pos with the primary first, and on rebuilding the server if the data differs."},
	{"mariadb-2", "The orders page took 9 seconds because a filter on customer_id scanned 4.2 million rows. Adding a composite key on customer_id and created_at brought it down to 30 ms."},
	{"mariadb-2", "EXPLAIN showed type ALL for a lookup on wp_postmeta.meta_value. The user agreed to index the first 32 characters, but only after testing the ALTER on a staging copy."},
	{"mariadb-3", "A mariadb-backup copy would not start on the test server because the prepare step had been left out. The user now wants a weekly trial restore, since an untested dump does not count."},
	{"mariadb-3", "The nightly mysqldump locked tables for six minutes. It was switched to --single-transaction and moved to the secondary, and the user asked for copies to be kept in a second Azure region."},
	{"mariadb-4", "Two checkout requests updated the same stock rows in opposite order, and one was rolled back with error 1213. Sorting the product ids before the updates removed the conflict."},
	{"mariadb-4", "InnoDB status showed a gap lock clash between a bulk delete and concurrent inserts into the sessions table. The user chose deleting in batches of 500 and having the application retry the losing transaction."},
	{"mariadb-5", "The data volume reached 97% because expire_logs_days was 0 and 310 GB of binlog files had piled up. The user set retention to seven days."},
	{"mariadb-5", "The agent was about to delete old mysql-bin files with rm to free space. The user stopped it: use PURGE BINARY LOGS, and only after checking which file the slowest replica is still reading."},
	{"web-1", "Nginx returned Bad Gateway during a sale because all 20 FPM children were waiting on a slow payment API. A five second timeout on that call helped more than raising pm.max_children."},
	{"web-1", "The FPM log said server reached pm.max_children just before each burst of 502s. With 80 MB per process and 8 GB of RAM, the user accepted a limit of 60 rather than the 200 first proposed."},
	{"web-2", "The certificate for shop.example.com expired on a Sunday because port 80 was closed and the HTTP-01 challenge failed. The user wants a warning when fewer than 14 days are left."},
	{"web-2", "Certbot had fetched a new certificate, yet browsers still saw the old one since nginx was never reloaded. A deploy hook that reloads nginx was added on all three hosts."},
	{"web-3", "Editors changed a price, but visitors saw the old one for an hour because the FastCGI cache was not purged on product updates. The user wants the affected URL cleared on save, not the whole cache."},
	{"web-3", "Cloudflare kept delivering last week's homepage after a deploy. HTML was being held with a one-day edge TTL, which the user cut to five minutes while leaving static assets alone."},
	{"web-4", "Scheduled posts were stuck as missed because DISABLE_WP_CRON was true and no system crontab entry had been created. The user wants wp cron event run --due-now called every minute."},
	{"web-4", "WooCommerce renewal events had not fired for two days on a low-traffic site, as nothing was visiting wp-cron.php. A fatal error in one plugin hook also stopped every event queued behind it."},
	{"web-5", "One address requested /.env, /wp-config.php.bak and 600 similar paths in two minutes. The user approved a fail2ban rule that bans a client for a day after ten such hits."},
	{"web-5", "A rule against scanners matched on the word curl in the user agent and also cut off the client's uptime monitor. The user prefers blocking by requested path, such as xmlrpc.php, with an allowlist."},
	{"observability-1", "Someone had promoted request_id to a Loki label, which created 480,000 streams in a day and slowed ingestion. The user wants it left in the log line and parsed at query time."},
	{"observability-1", "Promtail pushes failed with maximum active stream limit exceeded after client IPs became a label. The agreed set is now env, host, app and level, and anything unbounded goes to structured metadata."},
	{"observability-2", "The high CPU alert paged 37 times in one night for spikes lasting under a minute. The user asked for a 10 minute pending period before it goes off."},
	{"observability-2", "A memory rule flapped around its 80% threshold and sent firing and resolved messages all day. The user chose to fire at 90%, clear at 75%, and group messages by cluster."},
	{"observability-3", "The user fixed Loki retention at 30 days for production and 7 days for staging. Audit logs are the exception and stay for a year to satisfy a client contract."},
	{"observability-3", "Old log chunks were still in the bucket after 90 days even though a shorter period was configured. The compactor had retention_enabled set to false, so nothing was ever deleted."},
	{"observability-4", "During an incident the person on duty had to scroll past 42 panels to find the error rate. The user wants errors, latency and traffic in the first row and everything else in collapsed rows."},
	{"observability-4", "The user asked that every Grafana panel used on night shifts link to its runbook. He also rejected the pie charts, because they do not show when a problem began."},
	{"observability-5", "Spans from checkout and payments appeared under separate trace ids. The proxy between them stripped the traceparent header, and forwarding it joined the two halves in Tempo."},
	{"observability-5", "Requests vanished from Tempo once the API handed work to the email worker over RabbitMQ. The context was never put in the message headers, so the user wants it injected on publish and extracted on consume."},
	{"workflow-1", "The agent wrote Updated files as a commit subject and the user asked for a rewrite. He uses conventional prefixes such as fix: and feat:, with an imperative line under 72 characters."},
	{"workflow-1", "The user removed a generated co-author trailer and a bulleted list of touched files from the git log entry. The body should explain why the change was needed, since the diff shows the rest."},
	{"workflow-2", "After fixing a typo the agent sent the branch to origin without being told to. The user was annoyed and said local commits are fine once requested, but anything reaching the remote needs his yes."},
	{"workflow-2", "The user had approved merging one pull request, and the agent took that as consent for the next one too. Permission covers a single merge only, so it has to be requested each time."},
	{"workflow-3", "The user turned down six unit tests written for a simple getter. He wants coverage added when a bug is fixed or when logic branches, not for trivial code."},
	{"workflow-3", "A date parsing bug came back two weeks after it was fixed because nothing guarded against it. From now on the agent writes a failing regression test before correcting a reported defect."},
	{"workflow-4", "The user asked a yes or no question and got five paragraphs back. He wants the conclusion in the first sentence and supporting detail only when he requests it."},
	{"workflow-4", "Phrases like Great question and a closing recap irritated the user. He prefers replies that are plain and direct, without praise, emojis or a repeat of what was just said."},
	{"workflow-5", "A 1,900 line change mixed a rename, a schema migration and a new endpoint, and the reviewer gave up. The user wants these as three PRs, with the rename going first."},
	{"workflow-5", "The agent proposed cutting a 120 line fix into four stacked PRs. The user said that was excessive: one reviewable idea per PR, and small related edits can stay together."},
}

var newReports = []groupedReport{
	{"tui-1", "In a 14-row tmux pane the Allow and Deny buttons were pushed below the visible area, so the user approved a command blind. He wants the buttons pinned and the command preview shortened instead."},
	{"tui-1", "The agent traced a clipped permission dialog to a fixed height of 18 lines. The user chose to drop the border and the help line first whenever the window is shorter than that."},
	{"tui-2", "Ctrl+O did nothing for the user because his terminal multiplexer already captured it. He picked Ctrl+E for unfolding a truncated command result."},
	{"tui-2", "Pressing the expand key opened every collapsed bash result at once, 3,000 lines in total. The user corrected this: only the focused block should unfold, and the same key should fold it again."},
	{"tui-3", "Grey hint text was nearly invisible on the user's Solarized Light profile, with a measured ratio of 2.1:1. He asked for at least 4.5:1 on white backgrounds."},
	{"tui-3", "Background detection failed over SSH, and the app fell back to the dark palette with pale yellow warnings on cream. The user decided that a manual light/dark setting must override the detection."},
	{"tui-4", "Dragging the mouse over an answer also picked up the left gutter bars, which broke a pasted shell command. The user wants the clipboard to hold only the message itself."},
	{"tui-4", "Lines that were soft-wrapped at 80 columns arrived in the user's editor with hard line breaks. The cause was that the copy routine read the rendered rows and not the original message."},
	{"tui-5", "After pasting a screenshot the user saw a raw base64 string fill the input box. He asked for a short chip such as Image 1 with its dimensions."},
	{"tui-5", "Two pictures added to one prompt both carried the label Image 1, so the user could not tell which he was removing with backspace. Numbering now continues within the draft and each placeholder is deleted as one unit."},
	{"tui-6", "While reading an earlier message, the user was thrown to the bottom each time a new chunk arrived. He wants auto-follow to stop as soon as he scrolls up and resume only when he returns to the end."},
	{"tui-7", "Selecting 'Meeting Notes/plan v2.md' through the @ menu attached only 'Meeting', because the mention parser stopped at the first blank. The user prefers quoting the whole path over backslash escapes."},
	{"tui-8", "The user found the rotating jokes beside the busy indicator distracting. He wants it to name the current step and the elapsed seconds, for example Running tests 42s."},
	{"memory-1", "A note about the port used by one repository's dev server appeared in an unrelated codebase. The user said facts tied to a single repo must stay with that repo."},
	{"memory-1", "The agent had saved the preference for British spelling under the current workspace only. The user corrected it: personal habits apply everywhere and belong in the global scope."},
	{"memory-2", "An entry of 2,300 characters crowded out four others at recall time. The user set a ceiling of 500 characters for each saved lesson."},
	{"memory-2", "Saving failed without a clear message when a learned fact exceeded the size limit. The user wants an error stating the allowed and actual lengths, not silent truncation of the wording."},
	{"memory-3", "Recall returned three entries that all said to use pnpm, each phrased differently. The user asked for them to be merged into the newest one, keeping the oldest date as origin."},
	{"memory-3", "Near-identical lessons slipped past the similarity check because its threshold was 0.97. After testing 40 pairs the agent proposed 0.88, and the user accepted that an existing entry be updated instead of a twin being added."},
	{"memory-4", "The user rejected a generated project overview that listed every folder. He wants the brief to cover the purpose, the main architecture decisions and the current goals, and nothing a directory listing already shows."},
	{"memory-4", "The brief still named Postgres as the database two months after the move to SQLite. The user asked that this summary carry only stable facts and leave out sprint status."},
	{"memory-5", "A power loss left the memory database with a half-written WAL file, and the agent started with zero memories. The user wants the last good snapshot loaded automatically along with a visible warning."},
	{"memory-5", "After the process was killed during a save, the vector index held 212 rows while the table held 215. Rebuilding the index from the table on the next start fixed the mismatch."},
	{"memory-6", "The agent kept repeating that the API needs Node 16, a claim the user had disproved a week before. He wants a refuted entry removed outright, not merely ranked lower."},
	{"memory-7", "Labels had drifted into 'test', 'tests' and 'testing' for the same thing. The user approved a fixed list of 20 lowercase singular tags, and new ones need his agreement."},
	{"memory-8", "The first launch froze for 90 seconds while a 130 MB embedding file was fetched. The user wants that fetch to run in the background, with keyword search used until it finishes."},
	{"providers-1", "Five parallel requests received a 429 and all tried again after exactly one second, which triggered the limit again. The user approved exponential delays with random jitter."},
	{"providers-1", "The client ignored the retry-after header of 37 seconds and gave up after three quick attempts. The user decided the server's value always wins over the locally computed wait."},
	{"providers-2", "A follow-up tool call was rejected with a 400 because the signature of the previous thinking block had been dropped from the saved session. The agent found that such blocks must be persisted unchanged."},
	{"providers-2", "The user does not want a model's chain of thought mixed into the assistant text in the history table. It goes into its own column, together with the name of the provider that produced it."},
	{"providers-3", "The usage bar showed 61% while the API refused the request as too long at 200,000 tokens. The local estimate had left out the tool definitions, about 24,000 tokens."},
	{"providers-3", "Dividing characters by four undercounted Hindi text by more than half. The user asked for the count reported by the vendor to be used, and for compaction to begin at 80% of the model's maximum."},
	{"providers-4", "The user noticed his Anthropic key in plain text inside config.json and objected. Credentials must live in the system keyring, with an environment variable as the only alternative."},
	{"providers-4", "On a headless server no keyring service was available, so the saved OpenAI secret vanished after a restart. The user accepted a separate credentials file with mode 0600 for that case."},
	{"providers-5", "OpenAI refused a response schema because additionalProperties was not set to false on a nested object. The agent now adds it at every level before sending."},
	{"providers-5", "One vendor returned JSON wrapped in a markdown fence although a schema had been supplied. The user wants the reply validated against that schema and a mismatch reported, never repaired by guesswork."},
	{"providers-6", "A response stopped mid-sentence and the session waited 11 minutes, since the open SSE socket had no idle timeout. The user settled on aborting after 60 seconds without any event."},
	{"providers-7", "A timestamp at the top of the system prompt changed on every turn, so cache reads stayed at zero and a session cost $4.10 instead of roughly $0.60. The user had it moved behind the stable prefix."},
	{"providers-8", "Session titles and summaries were being generated by the most expensive model. The user chose Haiku as the preset for these helper tasks and wants it to be changeable separately from the main one."},
	{"ci-1", "The build failed with 'no space left on device' after old Docker layers had taken 78 GB on the rented runner machine. The user agreed to a nightly prune of images older than three days."},
	{"ci-1", "Leftover _work directories from cancelled jobs filled the 40 GB volume of runner-02. The user prefers a cleanup step at the end of each job over buying a bigger volume."},
	{"ci-2", "The agent tagged a release as 1.4.0, and the publishing workflow never started because it matches only names with a leading v. The user confirmed v1.4.0 as the format."},
	{"ci-2", "A breaking change to the config file had been planned as a patch bump. The user insisted on semantic versioning, so it became 3.0.0, preceded by a pre-release called v3.0.0-rc.1."},
	{"ci-3", "TestSessionExpiry failed in about one run out of 15 because it slept 50 ms and hoped the goroutine was done. The agent replaced the sleep with a channel signal and 500 repeats passed."},
	{"ci-3", "The user refused to raise a debounce test's timeout from 1 to 5 seconds, calling it hiding the problem. He asked for a fake clock so that the result no longer depends on machine speed."},
	{"ci-4", "A pull request was held up by 31 errcheck findings in files it had not touched. The user decided that golangci-lint should gate only on newly introduced issues."},
	{"ci-4", "The agent silenced a gosec warning with nolint to get the required check green. The user reverted that and said a suppression needs a written reason, while the line-length rule can become advisory."},
	{"ci-5", "The darwin/arm64 build broke on an Ubuntu host because the SQLite driver needed cgo. Switching to a pure Go driver let all four targets build with CGO_ENABLED=0."},
	{"ci-5", "A Linux binary crashed on Alpine with a missing glibc loader, since it had been linked dynamically. The user wants static musl builds for amd64 and arm64, and Apple targets compiled with zig cc."},
	{"ci-6", "Every job downloaded 600 MB of dependencies again because the cache key contained the commit hash. Keying on go.sum cut the setup step from 3 minutes to 20 seconds."},
	{"ci-7", "Users could not verify the published archives, as only checksums were attached. The user selected keyless cosign for signatures and does not want to maintain a long-lived GPG key."},
	{"ci-8", "Creating a release failed with 'Resource not accessible by integration', because GITHUB_TOKEN was read-only. The user allowed contents: write for that single job and kept the rest at read."},
	{"kubmin-1", "Comparing two clusters by total kWh misled the user, since one handled ten times the traffic. He chose joules per 1,000 successful requests as the basis for comparison."},
	{"kubmin-1", "For batch workloads the agent proposed watt-hours per pod. The user objected that pods differ in size and settled on energy per completed job, normalised by gigabytes processed."},
	{"kubmin-2", "Kepler's per-pod watts added up to 143 W while the wall meter read 188 W. The user wants the 24% gap shown openly as unattributed power and not spread over the pods."},
	{"kubmin-2", "On virtual machines without RAPL access the exporter falls back to a regression model, and its container figures were off by up to 35%. The user asked for those values to be marked as estimated."},
	{"kubmin-3", "A worker sitting at 6% CPU for nine days went unnoticed. The user wants a warning when a node stays below 15% CPU and 20% memory for 24 hours."},
	{"kubmin-3", "The idle-machine notification listed control plane hosts, which are meant to have spare capacity. The user had them excluded and wants each message to name the pods that prevent draining."},
	{"kubmin-4", "The user decided that the collector and its Helm chart are published under Apache 2.0, while the recommendation engine stays proprietary. The README had wrongly called the whole product open."},
	{"kubmin-4", "The agent was about to place the billing module in the public repository. The user stopped it: multi-tenant and billing code remain in the private one, and only the metric schema is shared with the community."},
	{"kubmin-5", "The free Electricity Maps tier covered just one zone, so clusters in Mumbai and Frankfurt could not both be served. The user accepted Ember yearly averages as the fallback."},
	{"kubmin-5", "Emissions for a UK site had been computed with a hard-coded 475 g/kWh. The user wants the live value from the National Grid API, with the provider and timestamp shown beside the figure."},
	{"kubmin-6", "For the operator presentation, the user wants the 5G core energy panel at top left and the savings figure next to it. He had the twelve node-level charts moved to a second tab."},
	{"kubmin-7", "The report counted only electricity and ignored the manufacturing of the servers. The user asked to add 1,300 kg CO2e per machine, spread over a four-year lifetime."},
	{"kubmin-8", "helm install left the kubmin DaemonSet pending because the chart did not tolerate the control-plane taint. The user wants tolerations exposed in values.yaml and a default namespace of kubmin-system."},
	{"ksctl-1", "The user settled on AWS and Azure as the first two platforms for ksctl and postponed Google Cloud, because nobody on the team can test it regularly."},
	{"ksctl-1", "Azure-specific resource group logic had leaked into the shared cluster code and broke creation on AWS. The user wants each vendor behind the same interface, without vendor checks in the core."},
	{"ksctl-2", "The user disliked the headline 'Revolutionising Kubernetes' as empty marketing. He replaced it with a plain sentence saying the tool creates a cluster with one command."},
	{"ksctl-2", "The hero section of the ksctl site promised 'production ready' although the project is in beta. The user had that phrase removed and the button text changed from Get Started Free to Read the docs."},
	{"ksctl-3", "Two teammates could not manage the same cluster because its state sat in a local JSON file on one laptop. The user chose MongoDB for shared use and kept local files as the default."},
	{"ksctl-3", "The agent suggested keeping the state document in an S3 bucket. The user turned it down for lack of a common solution across vendors and asked for a Kubernetes Secret driver instead."},
	{"ksctl-4", "An attempt to jump from 1.29 directly to 1.31 was refused by kubeadm. The user wants ksctl to step through each minor release and show the plan first."},
	{"ksctl-4", "All workers were drained together during a move to v1.32, which took a demo app offline. The user decided on control plane first, then one worker at a time with a health check in between."},
	{"ksctl-5", "Pending pods waited 12 minutes because no machine was added when capacity ran out. The user wants the pool to grow after 60 seconds of unschedulable pods, up to a configured maximum."},
	{"ksctl-5", "The pool shrank and grew every few minutes under a bursty load. The user set a ten-minute cooldown before removing a worker and a minimum of two, and preferred Karpenter to a home-made controller."},
	{"ksctl-6", "The user picked the teal #0FA3B1 over the earlier purple, which looked too close to another CNCF project. The ship icon stays, but without its gradient."},
	{"ksctl-7", "Cluster creation aborted at the load balancer step and left a VPC and three VMs running, costing $18 over a weekend. The user wants everything made so far to be deleted when a step fails."},
	{"ksctl-8", "The user allows the CLI to send the command name, version and operating system, but never cluster names or IP addresses. An opt-out flag must be mentioned on first run."},
	{"mariadb-1", "Replication on db-02 halted with error 1950 because someone had written a row directly on the replica, creating an out-of-order sequence number. The user wants read_only enforced there."},
	{"mariadb-1", "The agent proposed skipping the offending GTID with a counter to get the slave thread running. The user first wanted the rows on both sides compared, and that check revealed 14 missing orders."},
	{"mariadb-2", "The order search took 8.4 seconds, and EXPLAIN showed a full scan of 6 million rows. A composite index on customer_id and created_at brought it down to 30 ms."},
	{"mariadb-2", "Filtering wp_postmeta by meta_value read the entire table on each page view. The user approved a prefix index of 32 characters after testing it on staging, and wants such changes run outside office hours."},
	{"mariadb-3", "The nightly mariabackup had succeeded for weeks, but a test restore failed because the prepare step was never run. The user now requires a monthly restore drill on a spare host."},
	{"mariadb-3", "A mysqldump of the 220 GB shop database locked tables for 25 minutes. The user switched to physical copies, one full on Sunday and incrementals on the other days, stored in Azure Blob."},
	{"mariadb-4", "Two checkout requests updated stock rows in opposite order, and InnoDB rolled one back with error 1213. The agent fixed it by always locking products in ascending id order."},
	{"mariadb-4", "SHOW ENGINE INNODB STATUS revealed that a bulk UPDATE and a session cleanup were waiting on each other's gap locks. The user chose batches of 500 rows and one retry for the victim."},
	{"mariadb-5", "The /var/lib/mysql volume hit 100% as 310 GB of binlogs had piled up without any expiry. The user set binlog_expire_logs_seconds to seven days."},
	{"mariadb-5", "The agent wanted to rm old mysql-bin files to free space. The user corrected it: use PURGE BINARY LOGS, and only after confirming that every replica has already read them."},
	{"mariadb-6", "The kernel killed mariadbd because innodb_buffer_pool_size was 28 GB on a 32 GB host that also ran PHP. The user agreed to 18 GB and wants the hit ratio watched for a week."},
	{"mariadb-7", "When the primary db-01 lost its network, MaxScale promoted db-03 although it was 40 seconds behind. The user wants promotion blocked above five seconds of lag and a manual rejoin of the old primary."},
	{"mariadb-8", "The reporting login held ALL PRIVILEGES on *.* and could connect from any host. The user had it reduced to SELECT on one schema, restricted to the 10.0.4.% subnet."},
	{"web-1", "Nginx returned 502 during a sale because all 20 php-fpm children were stuck waiting for a slow payment API. The user wants a five-second timeout on that call before raising pm.max_children."},
	{"web-1", "The FPM log said 'server reached pm.max_children' 46 times in an hour, matching the bad gateway spikes. At about 90 MB per process the machine could hold 35, so the limit was raised from 15 to 30."},
	{"web-2", "The shop's Let's Encrypt certificate expired on a Sunday, since the HTTP challenge was redirected to a login page. The user wants a warning 14 days before expiry."},
	{"web-2", "Certbot had fetched a new certificate, yet browsers still saw the old one because nginx was never reloaded. The agent added a deploy hook, and the user wants the same on all six proxies."},
	{"web-3", "Editors changed a price, but visitors saw the previous amount for an hour. The FastCGI cache was purged only for the post itself and not for the category and home pages that list it."},
	{"web-3", "Cloudflare kept delivering an old version of the news page after a publish, as its HTML lifetime was one day. The user cut this to five minutes and refused a full purge on each edit."},
	{"web-4", "Scheduled posts missed their publishing time on a quiet site, since wp-cron only fires when someone visits. The user wants DISABLE_WP_CRON set and a system timer every five minutes."},
	{"web-4", "The subscription renewal hook had been overdue for three days because a fatal error in another plugin's event ended each run early. The agent found it with wp cron event run --due-now."},
	{"web-5", "One address requested /.env, /wp-config.php.bak and 900 similar paths within two minutes. The user asked for a fail2ban jail that bans after ten such 404s for 24 hours."},
	{"web-5", "A rule rejecting all xmlrpc.php traffic also cut off the client's Jetpack connection. The user wants scanners stopped at the firewall, with Automattic's address ranges on an allow list."},
	{"web-6", "A client could not add a 180 MB video to the media library and got a 413. PHP permitted 256 MB, but nginx's client_max_body_size was still 64 MB; the user wants both kept equal."},
	{"web-7", "After moving from example.org to example.com, the browser reported too many redirects. siteurl still held the old name, so WordPress and nginx kept sending visitors back and forth."},
	{"web-8", "Order confirmations reached Gmail's junk folder because the server's IP was missing from the SPF record and DKIM was not set up. The user decided to relay through Postmark."},
	{"observability-1", "Promtail attached request_id as a label and created 480,000 streams in a day, which made queries time out. The user wants it kept in the log line and extracted at query time."},
	{"observability-1", "Ingestion was refused with 'maximum active stream limit exceeded' after pod IPs became an index field. The user limited Loki to five labels: env, cluster, namespace, app and level."},
	{"observability-2", "The CPU alarm paged the user 37 times in one night for spikes shorter than a minute. He had the condition changed so that it must hold for ten minutes."},
	{"observability-2", "A disk rule toggled between firing and resolved around the 80% mark. The user prefers a prediction of the volume being full within 24 hours, and asked for the static threshold to be dropped."},
	{"observability-3", "An investigation of an incident from six weeks ago failed because Loki had already discarded everything beyond 30 days. The user extended retention to 90 days for production only."},
	{"observability-3", "The agent assumed a year of storage for access logs. The user corrected that to 14 days because they contain IP addresses, while audit logs must be available for 12 months."},
	{"observability-4", "During a night page the user had to open seven Grafana boards to find the failing service. He wants one start page with error rate, latency and recent deployments per service."},
	{"observability-4", "The person on duty overlooked a red panel placed below 40 green ones. The user asked for unhealthy services to be sorted to the top, with a runbook link in each panel."},
	{"observability-5", "Spans from checkout and payment showed up as two unrelated traces, since the proxy between them stripped the traceparent header. Allowing the header through joined them."},
	{"observability-5", "Calls passing through RabbitMQ ended at the producer in Tempo and the consumer began a new trace. The user wants the context carried in message headers and rejected a custom correlation id."},
	{"observability-6", "Log lines from web-03 appeared to precede the requests that caused them, as its clock ran 48 seconds behind. chrony had been stopped there; the user wants an offset above one second reported."},
	{"observability-7", "A planned database upgrade paged two colleagues because nobody had muted the notifications. The user wants a silence limited to the affected host, with an end time and a comment, created before work starts."},
	{"observability-8", "The monthly Mimir bill rose from $310 to $890, mostly due to histogram buckets nobody queried. The user approved dropping 60 unused series families and scraping development every 60 seconds."},
	{"workflow-1", "The agent wrote 'Updated some files' as the commit subject. The user wants the conventional form, such as fix(auth): reject expired tokens, in the imperative and below 72 characters."},
	{"workflow-1", "The user removed a generated co-author trailer and a bulleted file list from a commit. The body should explain why the change was needed, since the diff already shows what changed."},
	{"workflow-2", "Once the tests were green, the agent sent its branch to origin without permission. The user was annoyed and said that local commits are fine but anything leaving the machine needs his yes."},
	{"workflow-2", "The user had approved merging one pull request, and the agent took this as consent for the next. He clarified that each merge into main requires a fresh confirmation."},
	{"workflow-3", "A date parsing bug came back three weeks after it was fixed. The user now expects every bug fix to include a regression test that fails without the fix."},
	{"workflow-3", "The agent produced 14 unit tests for simple getters, and the user deleted them. He wants coverage for new behaviour and edge cases, not for trivial code or pure renames."},
	{"workflow-4", "The user asked whether a port was open and received five paragraphs. He wants the result in the first sentence and details only on request."},
	{"workflow-4", "Phrases like 'Great question!' and closing offers of further help irritated the user. He prefers a sober voice that admits uncertainty plainly and contains no praise or emojis."},
	{"workflow-5", "A 2,400-line change mixed a refactor with a new export feature, and the reviewer gave up. The user asked for the refactor to be submitted first and the feature on top of it."},
	{"workflow-5", "The agent divided a small rename into four PRs, which the user found excessive. His rule is one PR per reviewable idea, with database migrations always separate from application code."},
	{"workflow-6", "The user struck out remarks such as '// increment counter' above obvious lines. He only wants an explanation where the reason is not visible, for example a workaround with a link to the upstream bug."},
	{"workflow-7", "Three helper agents edited the same package in parallel and overwrote each other's changes. The user wants delegation limited to independent parts, with the main agent verifying every result itself."},
	{"workflow-8", "DESIGN.md still described a polling loop that had been replaced by webhooks a month earlier. The user wants the document edited in the same change that alters the architecture."},
}
