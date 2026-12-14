package scheduler

import (
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/2panel-dev/2panel/internal/model"
)

// watchEventOp maps the persisted event names (model.EventWrite/Create/Remove)
// to the fsnotify.Op bits that should trigger a run. A rename away from the
// watched path is treated as a remove because the original path is gone.
var watchEventOp = map[string]fsnotify.Op{
	model.EventWrite:  fsnotify.Write,
	model.EventCreate: fsnotify.Create,
	model.EventRemove: fsnotify.Remove | fsnotify.Rename,
}

// watchEntry is a single live inotify watcher for one enabled FileWatch task.
// sizeState tracks the directory-size trigger baselines for one watched root.
type sizeState struct {
	armed    bool
	baseline int64
	over     bool
	// lastSize / changedAt implement the "stable for N seconds" gate: a
	// qualifying trigger only fires once the observed total has stayed
	// unchanged for watch.SizeStableSeconds (0 = fire as soon as it qualifies).
	lastSize  int64
	changedAt time.Time
}

// pendingEvent remembers the last qualifying fsnotify event for one path
// while its trailing debounce window is still open. gen ties the entry to the
// timer that scheduled it, so a superseded timer's late callback can never
// fire a newer event early.
type pendingEvent struct {
	eventType string
	path      string
	gen       uint64
}

type watchEntry struct {
	watch   *model.FileWatch
	watcher *fsnotify.Watcher
	roots   []string
	mu      sync.Mutex
	// pending holds the last qualifying event per path while its trailing
	// debounce window is open; timers fire exactly one run per path once the
	// path has been quiet for watch.Debounce seconds. genSeq numbers every
	// schedule so stale timer callbacks are recognisable.
	pending map[string]*pendingEvent
	timers  map[string]*time.Timer
	genSeq  uint64
	done    chan struct{}
	once    sync.Once
	// sizeStates is only touched by the sizeLoop goroutine, one entry per root.
	sizeStates map[string]*sizeState
}

// WatchManager owns every registered fsnotify.Watcher. Each enabled FileWatch
// task gets exactly one watcher; Stop removes and closes it so inotify file
// descriptors are never leaked when a task is disabled or deleted.
type WatchManager struct {
	mu      sync.Mutex
	entries map[uint]*watchEntry
}

func newWatchManager() *WatchManager {
	return &WatchManager{entries: make(map[uint]*watchEntry)}
}

// Start registers a watcher for every path of the task and spawns the event
// loop. Paths that do not exist yet are re-added in the background so the task
// starts watching them as soon as they appear. handle is invoked synchronously
// per accepted event and must not block; the service layer launches the actual
// command asynchronously.
func (m *WatchManager) Start(watch *model.FileWatch, handle func(*model.FileWatch, string, string)) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// stop any previous watcher for the same task id before taking over
	if old, ok := m.entries[watch.ID]; ok {
		old.close()
	}

	entry := &watchEntry{
		watch: watch,
		roots: splitPaths(watch.Paths),
		done:  make(chan struct{}),
		// pending/timers start empty so the very first event for any path is
		// scheduled normally.
		pending:    make(map[string]*pendingEvent),
		timers:     make(map[string]*time.Timer),
		sizeStates: make(map[string]*sizeState),
	}

	// The fsnotify watcher is only needed when the status mode is enabled and
	// file events are configured; size-only / capacity-only tasks run without
	// any inotify descriptor. A disabled mode never observes anything, but its
	// configuration stays intact for the next time it is switched on.
	if watch.StatusEnabled && strings.TrimSpace(watch.Events) != "" {
		watcher, err := fsnotify.NewWatcher()
		if err != nil {
			return err
		}
		entry.watcher = watcher

		var retry []string
		for _, p := range entry.roots {
			if err := addWatchPath(watcher, watch.Recursive, p); err != nil {
				log.Printf("filewatch [%s] add path %s failed: %v", watch.Name, p, err)
				retry = append(retry, p)
			}
		}
		// Missing/un-addable paths are retried in the background rather than
		// failing the whole task; a directory may legitimately not exist yet.
		if len(retry) > 0 {
			go retryAdd(entry, retry)
		}
		go entry.loop(handle)
	}

	// Directory-size trigger poller (threshold / delta), independent of
	// fsnotify. Only runs while the capacity mode is switched on.
	if watch.CapacityEnabled && (watch.SizeThreshold > 0 || watch.SizeDelta > 0) {
		go entry.sizeLoop(handle)
	}

	m.entries[watch.ID] = entry
	return nil
}

// Stop closes and forgets the watcher for the given task id. It is idempotent
// and safe to call for disabled / never-started tasks.
func (m *WatchManager) Stop(id uint) {
	m.mu.Lock()
	entry, ok := m.entries[id]
	if ok {
		delete(m.entries, id)
	}
	m.mu.Unlock()
	if ok {
		entry.close()
	}
}

// StopAll closes every registered watcher. Used on graceful shutdown and before
// restoring a backup so no inotify descriptor survives.
func (m *WatchManager) StopAll() {
	m.mu.Lock()
	entries := m.entries
	m.entries = make(map[uint]*watchEntry)
	m.mu.Unlock()
	for _, e := range entries {
		e.close()
	}
}

// IsWatching reports whether a live watcher is registered for the task id.
func (m *WatchManager) IsWatching(id uint) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.entries[id]
	return ok
}

func (e *watchEntry) close() {
	e.once.Do(func() {
		close(e.done)
		// Drop armed trailing-debounce timers and pending events: nothing may
		// fire after the watcher is gone.
		e.mu.Lock()
		for p, tm := range e.timers {
			tm.Stop()
			delete(e.timers, p)
		}
		for p := range e.pending {
			delete(e.pending, p)
		}
		e.mu.Unlock()
		if e.watcher != nil {
			_ = e.watcher.Close()
		}
	})
}

// sizeLoop polls the total size of every watched root and fires size-threshold
// / size-delta events through the same handle callback as fsnotify events.
// Threshold is edge-triggered (fires when crossing up, re-arms when it drops
// back below); delta fires when the size drifts from the baseline by the
// configured amount in the configured direction (up / down / any) and then
// re-baselines. When SizeStableSeconds > 0 both kinds of trigger are held back
// until the computed total has stayed unchanged for that long, so spikes from
// files that are still being copied do not fire.
func (e *watchEntry) sizeLoop(handle func(*model.FileWatch, string, string)) {
	watch := e.watch
	interval := time.Duration(watch.SizeInterval) * time.Second
	if interval < 10*time.Second {
		interval = 10 * time.Second
	}
	// First pass establishes baselines and fires if a threshold is already met
	// (subject to the settle gate) when monitoring starts.
	e.checkSizes(handle)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-e.done:
			return
		case <-ticker.C:
			e.checkSizes(handle)
		}
	}
}

// checkSizes runs one polling round over every watched root.
//
// Trigger semantics per root:
//   - threshold: edge-triggered. Fires when the total crosses up through the
//     limit and re-arms when it drops back below.
//   - delta: fires when the total drifts from the baseline by at least
//     SizeDelta in the configured direction (SizeDirUp / SizeDirDown /
//     SizeDirAny), then re-baselines. In directional modes the baseline also
//     follows the opposite direction (up follows the trough, down follows the
//     peak) so a shrink never accumulates toward an "up" trigger and vice
//     versa.
//   - settle gate: when SizeStableSeconds > 0, a qualifying trigger waits
//     until the observed total has been unchanged for that long. Any further
//     size change restarts the wait; dropping out of the qualifying state
//     cancels it.
func (e *watchEntry) checkSizes(handle func(*model.FileWatch, string, string)) {
	watch := e.watch
	for _, root := range e.roots {
		size := dirSize(watch, root)
		st := e.sizeStates[root]
		if st == nil {
			// First observation: establish the baseline. Treating it as a
			// fresh change means a task that starts over its threshold with a
			// settle window configured fires only once the size proves stable.
			st = &sizeState{lastSize: size, changedAt: time.Now()}
			e.sizeStates[root] = st
		} else if size != st.lastSize {
			st.lastSize = size
			st.changedAt = time.Now()
		}
		settled := watch.SizeStableSeconds == 0 ||
			time.Since(st.changedAt) >= time.Duration(watch.SizeStableSeconds)*time.Second

		if !st.armed {
			st.armed = true
			st.baseline = size
		}

		if watch.SizeThreshold > 0 {
			above := size >= watch.SizeThreshold
			if above && !st.over && settled {
				st.over = true
				st.baseline = size
				handle(watch, model.EventSizeThreshold, root)
				continue
			}
			if !above {
				st.over = false
			}
		}

		if watch.SizeDelta > 0 {
			signed := size - st.baseline
			switch watch.SizeDeltaDir {
			case model.SizeDirUp:
				// Only growth triggers. The baseline follows the trough so a
				// shrink never accumulates toward a trigger.
				if size < st.baseline {
					st.baseline = size
					signed = 0
				}
				if signed >= watch.SizeDelta && settled {
					st.baseline = size
					handle(watch, model.EventSizeDelta, root)
				}
			case model.SizeDirDown:
				// Only shrink triggers. The baseline follows the peak.
				if size > st.baseline {
					st.baseline = size
					signed = 0
				}
				if -signed >= watch.SizeDelta && settled {
					st.baseline = size
					handle(watch, model.EventSizeDelta, root)
				}
			default: // model.SizeDirAny — either direction triggers.
				abs := signed
				if abs < 0 {
					abs = -abs
				}
				if abs >= watch.SizeDelta && settled {
					st.baseline = size
					handle(watch, model.EventSizeDelta, root)
				}
			}
		}
	}
}

// loop consumes fsnotify events for the lifetime of the watcher. It filters by
// the task's configured event types and applies the trailing debounce before
// invoking handle.
func (e *watchEntry) loop(handle func(*model.FileWatch, string, string)) {
	defer e.close()
	for {
		select {
		case ev, ok := <-e.watcher.Events:
			if !ok {
				return
			}
			// fsnotify reports IN_MOVED_FROM / IN_MOVED_TO as a single Rename
			// op. Editors and screenshot tools write a temp file and rename it
			// into place, so a rename INTO the watched tree means a new file
			// appeared (create) while a rename away means it is gone (remove).
			// Decide by whether the reported path still exists on disk.
			op := ev.Op
			if op&fsnotify.Rename != 0 {
				if _, err := os.Stat(ev.Name); err != nil {
					op = fsnotify.Remove
				} else {
					op = fsnotify.Create
				}
			}
			eventType := matchEvent(e.watch.Events, op)
			if eventType == "" {
				continue
			}
			if !pathAllowed(e.watch, ev.Name) {
				continue
			}
			// A newly created directory in a recursive watch must be registered
			// so files created below it start producing events too.
			if eventType == model.EventCreate && e.watch.Recursive {
				if info, err := os.Stat(ev.Name); err == nil && info.IsDir() {
					_ = addWatchPath(e.watcher, true, ev.Name)
				}
			}
			// Trailing debounce: events for the same path keep postponing the
			// run; it fires exactly once, Debounce seconds after the last
			// event for that path. This is what makes a big file's long write
			// burst collapse into a single run after the copy settles instead
			// of firing once per second. Distinct paths debounce
			// independently. Debounce == 0 keeps the old behaviour: every
			// accepted event triggers immediately.
			if e.watch.Debounce > 0 {
				e.scheduleTrailing(eventType, ev.Name, handle)
				continue
			}
			// if a configured root path itself disappeared, re-add it in the
			// background so the watch resumes when it comes back
			if eventType == model.EventRemove && contains(e.roots, ev.Name) {
				go retryAdd(e, []string{ev.Name})
			}
			handle(e.watch, eventType, ev.Name)
		case err, ok := <-e.watcher.Errors:
			if !ok {
				return
			}
			log.Printf("filewatch [%s] watcher error: %v", e.watch.Name, err)
		case <-e.done:
			return
		}
	}
}

// scheduleTrailing records the event as pending for path and (re)arms the
// trailing timer. Every new event for the path pushes the run further into
// the future, so a continuous burst produces exactly one run once the path
// has been quiet for watch.Debounce seconds.
func (e *watchEntry) scheduleTrailing(eventType, path string, handle func(*model.FileWatch, string, string)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	select {
	case <-e.done:
		return
	default:
	}
	e.genSeq++
	gen := e.genSeq
	e.pending[path] = &pendingEvent{eventType: eventType, path: path, gen: gen}
	if tm, ok := e.timers[path]; ok {
		tm.Stop()
	}
	e.timers[path] = time.AfterFunc(time.Duration(e.watch.Debounce)*time.Second, func() {
		e.firePending(path, gen, handle)
	})
}

// firePending runs the coalesced event for one path when its trailing window
// finally expires. gen must match the pending entry: if a newer event has
// been scheduled in the meantime (or the entry was cleared on close) the
// stale callback is discarded without firing.
func (e *watchEntry) firePending(path string, gen uint64, handle func(*model.FileWatch, string, string)) {
	e.mu.Lock()
	pe := e.pending[path]
	if pe == nil || pe.gen != gen {
		e.mu.Unlock()
		return
	}
	delete(e.pending, path)
	delete(e.timers, path)
	e.mu.Unlock()
	select {
	case <-e.done:
		return
	default:
	}
	handle(e.watch, pe.eventType, pe.path)
}

// matchEvent translates an fsnotify.Op into the configured event name, or ""
// when the op is not enabled for this task.
func matchEvent(enabledEvents string, op fsnotify.Op) string {
	for _, name := range strings.Split(enabledEvents, ",") {
		name = strings.TrimSpace(name)
		if mask, ok := watchEventOp[name]; ok && op&mask != 0 {
			return name
		}
	}
	return ""
}

// splitPaths splits the newline-separated paths field into cleaned absolute
// paths, dropping empty lines.
func splitPaths(paths string) []string {
	var out []string
	for _, line := range strings.Split(paths, "\n") {
		p := strings.TrimSpace(line)
		if len(p) == 0 {
			continue
		}
		out = append(out, p)
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// retryAdd periodically re-adds paths that could not be watched yet (they did
// not exist when the watcher started, or a watched root was deleted), until
// they register or the entry is closed. It only re-registers inotify watches;
// it never inspects file contents, so it is not a polling change-detection
// loop.
func retryAdd(e *watchEntry, paths []string) {
	for {
		select {
		case <-e.done:
			return
		case <-time.After(2 * time.Second):
		}
		missing := false
		for _, p := range paths {
			if err := addWatchPath(e.watcher, e.watch.Recursive, p); err != nil {
				missing = true
			}
		}
		if !missing {
			return
		}
	}
}
