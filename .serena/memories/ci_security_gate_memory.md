# The security gate and runner memory

govulncheck's symbol scan of this tree needs about 12 GB with `GOMEMLIMIT` set
and was OOM-killed at 13.6 GB without it (2027-01, 15 GB machine); golangci-lint
peaks at 6.4 GB. A hosted runner has 16 GB. When it runs out, the job does not
fail cleanly: the runner stops answering, the job ends about 50 minutes later
with "lost communication with the server", the step stays `in_progress` and the
log is a 404.

- In CI the scan runs once, in the "Govulncheck" step, which sets `GOMEMLIMIT`
  and a time limit. "Security checks" runs `security-check.sh --skip-vuln`.
  Never add a second, unlimited scan to a job.
- `security-check.sh` without the flag still scans, and refuses unknown options.
  `scripts/security-check_test.sh` holds both.
- To tell a lost runner from a failed check, read the check run's annotations:
  `gh api repos/gsoultan/hermod/check-runs/<job id>/annotations`.
