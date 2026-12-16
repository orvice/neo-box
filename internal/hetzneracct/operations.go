package hetzneracct

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"butterfly.orx.me/core/log"
	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	"go.orx.me/apps/neo-box/internal/hetzner"
	hzrepo "go.orx.me/apps/neo-box/internal/repo/hetzner"
)

const (
	// writeTimeout bounds sending one change; a change still unanswered
	// after it is logged as unknown.
	writeTimeout  = time.Minute
	maxErrorChars = 1000
)

// Actor is who starts a change.
type Actor struct {
	ID, Name string
}

// schedulerActor is who the snapshot scheduler acts as.
var schedulerActor = Actor{ID: "scheduler", Name: "Neo Box scheduled snapshots"}

// sent is what sending a change returned.
type sent struct {
	// actions are the asynchronous Hetzner actions the change started;
	// operate waits for them.
	actions []*hcloud.Action
	// resourceID is the id of a resource the change created.
	resourceID string
	// resourceName names the resource when it was not known before the
	// change (a create).
	resourceName string
	// after is the state after the change when sending already tells it.
	after map[string]string
	// payload is what the caller gets back in OperationResult.Payload.
	payload any
}

// plan is one change about to be sent, prepared under the resource lock.
type plan struct {
	kind         hzrepo.Kind
	resourceID   string
	resourceName string
	action       string
	// summary says what is asked, in words. It never holds credentials.
	summary string
	// before is the state the change starts from.
	before map[string]string
	// send makes the change with the never-retrying client.
	send func(ctx context.Context, c *hcloud.Client) (sent, error)
	// after reads the state after a successful change; failures are
	// ignored.
	after func(ctx context.Context) map[string]string
	// timeout bounds the wait for the Hetzner actions; zero means the
	// manager's default for interactive changes.
	timeout time.Duration
}

// OperationResult is the outcome of a change that was sent (or found
// unnecessary).
type OperationResult struct {
	// Operation is the logged operation; nil when nothing needed doing.
	Operation *hzrepo.Operation
	// NoChange: the resource already was in the requested state; nothing
	// was sent and nothing logged.
	NoChange bool
	// Completed is false when Hetzner accepted the change but its action had
	// not finished in time: the operation is logged as unknown.
	Completed bool
	// ResourceID is the id of the resource a create produced.
	ResourceID string
	// Payload is the resource a create returned (a snapshot image, an SSH
	// key); nil when the change did not finish creating one.
	Payload any
	// LogErr is set when the outcome could not be logged; the change was
	// made all the same and the log shows it pending.
	LogErr error
}

func noChange() *OperationResult { return &OperationResult{NoChange: true, Completed: true} }

// lockResource tries to take the mutex of one resource. A change reads the
// resource and writes it back (or waits for an action that holds it) under
// the lock, so Neo Box never interleaves two changes to it. It does not wait:
// a held lock is ErrBusy.
func (m *Manager) lockResource(key string) (unlock func(), err error) {
	v, _ := m.locks.LoadOrStore(key, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	if !mu.TryLock() {
		return nil, ErrBusy
	}
	return mu.Unlock, nil
}

func resourceLockKey(kind hzrepo.Kind, connectionID, id string) string {
	return string(kind) + "/" + connectionID + "/" + id
}

// operate takes the resource lock, lets prepare read the current state and
// plan the change, logs it as pending, sends it once, waits for its Hetzner
// actions and logs the outcome, like cloudflareacct's operate: without the
// pending entry nothing is sent, a refused or failed change is logged as
// failed, and a change whose answer never came is logged as unknown and not
// sent again. prepare returns a nil plan when there is nothing to do.
func (a *Account) operate(ctx context.Context, actor Actor, lockKey string, prepare func(ctx context.Context) (*plan, error)) (*OperationResult, error) {
	logger := log.FromContext(ctx)
	unlock, err := a.m.lockResource(lockKey)
	if err != nil {
		return nil, err
	}
	defer unlock()

	p, err := prepare(ctx)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return noChange(), nil
	}

	op := &hzrepo.Operation{
		ID: a.m.newID(), UserID: a.conn.UserID, ConnectionID: a.conn.ID,
		Kind: p.kind, ResourceID: p.resourceID, ResourceName: p.resourceName,
		Action: p.action, RequestedSummary: truncate(p.summary, maxErrorChars),
		Before: p.before, Status: hzrepo.StatusPending,
		ActorID: actor.ID, ActorName: actor.Name, CreatedAt: a.m.now(),
	}
	if err := a.m.repo.CreateOperation(ctx, op); err != nil {
		logger.Error("log hetzner operation failed", "connection_id", a.conn.ID, "resource", p.resourceID, "action", p.action, "err", err)
		return nil, fmt.Errorf("%w: %v", ErrLogUnavailable, err)
	}

	// The change and its log entry finish even when the caller goes away.
	base := context.WithoutCancel(ctx)
	wctx, cancel := context.WithTimeout(base, writeTimeout)
	res, sendErr := a.sendOnce(wctx, p.send)
	cancel()

	var (
		outErr    error
		completed bool
	)
	switch {
	case sendErr != nil:
		op.Status = hzrepo.StatusFailed
		if hetzner.IsUncertain(sendErr) {
			op.Status = hzrepo.StatusUnknown
		}
		op.Error = truncate(sendErr.Error(), maxErrorChars)
		outErr = a.classifyWrite(ctx, sendErr)
	default:
		completed, outErr = a.finishSent(base, op, p, res)
	}
	op.FinishedAt = a.m.now()

	var logErr error
	if ferr := a.m.repo.FinishOperation(context.WithoutCancel(ctx), op); ferr != nil {
		logger.Error("log hetzner operation outcome failed", "operation_id", op.ID, "status", op.Status, "err", ferr)
		logErr = ferr
	}
	if outErr != nil {
		return nil, outErr
	}
	return &OperationResult{Operation: op, Completed: completed, ResourceID: res.resourceID, Payload: res.payload, LogErr: logErr}, nil
}

// finishSent waits for the Hetzner actions of a change that was sent and
// sets the operation's status, error and after. It returns whether the
// change completed, and an error when an action failed.
func (a *Account) finishSent(ctx context.Context, op *hzrepo.Operation, p *plan, res sent) (bool, error) {
	if res.resourceID != "" && op.ResourceID == "" {
		op.ResourceID = res.resourceID
	}
	if res.resourceName != "" && op.ResourceName == "" {
		op.ResourceName = res.resourceName
	}
	if len(res.actions) > 0 {
		ids := make([]string, 0, len(res.actions))
		for _, act := range res.actions {
			ids = append(ids, strconv.FormatInt(act.ID, 10))
		}
		op.HetznerActionID = strings.Join(ids, ",")

		timeout := p.timeout
		if timeout <= 0 {
			timeout = a.m.cfg.actionTimeout()
		}
		wctx, cancel := context.WithTimeout(ctx, timeout)
		err := a.api.HC.Action.WaitFor(wctx, res.actions...)
		cancel()
		if err != nil {
			var actErr hcloud.ActionError
			if errors.As(err, &actErr) {
				op.Status = hzrepo.StatusFailed
				op.Error = truncate(actErr.Error(), maxErrorChars)
				id := int64(0)
				if act := actErr.Action(); act != nil {
					id = act.ID
				}
				return false, &ActionFailedError{ID: id, Message: actErr.Message}
			}
			// Timed out, or polling failed: Hetzner accepted the change but
			// its outcome is not known.
			op.Status = hzrepo.StatusUnknown
			if errors.Is(err, context.DeadlineExceeded) {
				op.Error = fmt.Sprintf("Hetzner accepted the change but its action %s had not finished after %s; refresh to see the outcome",
					op.HetznerActionID, timeout.Round(time.Second))
			} else {
				op.Error = truncate("could not follow the Hetzner action: "+err.Error(), maxErrorChars)
			}
			op.After = res.after
			return false, nil
		}
	}
	op.Status = hzrepo.StatusSucceeded
	op.After = res.after
	if p.after != nil {
		actx, cancel := context.WithTimeout(ctx, 20*time.Second)
		if st := p.after(actx); st != nil {
			op.After = st
		}
		cancel()
	}
	return true, nil
}

// sendOnce sends a change. A 429 means Hetzner did not process the request,
// so only that is sent again; every other failure is returned as it is.
func (a *Account) sendOnce(ctx context.Context, send func(context.Context, *hcloud.Client) (sent, error)) (sent, error) {
	var (
		res sent
		err error
	)
	retries := a.m.cfg.rateLimitRetries()
	for attempt := 0; ; attempt++ {
		res, err = send(ctx, a.write.HC)
		if err == nil || !hetzner.IsRateLimited(err) || attempt >= retries {
			return res, err
		}
		delay := time.Duration(attempt+1) * 500 * time.Millisecond
		if a.m.cfg.RetryBackoff != nil {
			delay = a.m.cfg.RetryBackoff(attempt)
		}
		select {
		case <-ctx.Done():
			return res, err
		case <-time.After(delay):
		}
	}
}

// --- state summaries for the log ---

func joinLabels(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+labels[k])
	}
	return strings.Join(parts, ",")
}

func boolStr(b bool) string { return strconv.FormatBool(b) }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// ListOperations returns one page of the connection's operation log, newest
// first, and how many operations match in all.
func (a *Account) ListOperations(ctx context.Context, kind hzrepo.Kind, resourceID string, offset, limit int) ([]*hzrepo.Operation, int, error) {
	return a.m.repo.ListOperations(ctx, hzrepo.OperationFilter{
		UserID: a.conn.UserID, ConnectionID: a.conn.ID, Kind: kind, ResourceID: resourceID,
		Offset: offset, Limit: limit,
	})
}
