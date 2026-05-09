//go:build windows

package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"autoclicker/internal/clicker"
	"autoclicker/internal/config"
	"autoclicker/internal/hotkey"
)

type app struct {
	mu           sync.Mutex
	configPath   string
	settings     config.Settings
	runner       *clicker.Runner
	driver       *clicker.WindowsDriver
	hotkeys      *hotkey.Service
	hotkeyEvents <-chan int
	server       *http.Server
	serverURL    string
	status       string
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	configPathFlag := flag.String("config", "", "path to config.json")
	noBrowser := flag.Bool("no-browser", false, "start the local server without opening a browser")
	flag.Parse()

	configPath := *configPathFlag
	if configPath == "" {
		resolved, err := config.ResolvePath()
		if err != nil {
			log.Fatal(err)
		}
		configPath = resolved
	}

	settings, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		if err := config.Save(configPath, settings); err != nil {
			log.Fatalf("create config: %v", err)
		}
	}

	driver, err := clicker.NewWindowsDriver()
	if err != nil {
		log.Fatal(err)
	}

	runner := clicker.New(driver)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app := &app{
		configPath: configPath,
		settings:   settings,
		runner:     runner,
		driver:     driver,
		status:     "Ready",
	}

	hotkeys, hotkeyEvents, err := hotkey.Start([]hotkey.Definition{
		{ID: 1, Name: "toggle", Spec: settings.ToggleHotkey},
		{ID: 2, Name: "reload", Spec: settings.ReloadHotkey},
		{ID: 3, Name: "quit", Spec: settings.QuitHotkey},
	})
	if err != nil {
		log.Fatal(err)
	}
	app.hotkeys = hotkeys
	app.hotkeyEvents = hotkeyEvents
	defer app.hotkeys.Stop()

	serverURL, shutdownServer, err := app.startServer()
	if err != nil {
		log.Fatal(err)
	}
	defer shutdownServer()
	app.serverURL = serverURL

	log.Printf("UI ready at %s", serverURL)
	log.Printf("Config file: %s", configPath)
	if !*noBrowser {
		if err := openBrowser(serverURL); err != nil {
			log.Printf("open browser: %v", err)
		}
	}

	for {
		select {
		case <-ctx.Done():
			app.stopRunner()
			return
		case id, ok := <-app.hotkeyEvents:
			if !ok {
				return
			}
			switch id {
			case 1:
				if app.runner.Running() {
					app.stopRunner()
					app.setStatus("Stopped")
				} else if err := app.startRunner(); err != nil {
					app.setStatus(err.Error())
					log.Printf("start failed: %v", err)
				} else {
					app.setStatus("Running")
				}
			case 2:
				if err := app.reloadConfig(); err != nil {
					app.setStatus(err.Error())
					log.Printf("reload failed: %v", err)
				} else {
					app.setStatus("Reloaded from disk")
				}
			case 3:
				app.stopRunner()
				return
			}
		}
	}
}

func (a *app) startServer() (string, func(), error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", a.handleIndex)
	mux.HandleFunc("/api/state", a.handleState)
	mux.HandleFunc("/api/start", a.handleStart)
	mux.HandleFunc("/api/stop", a.handleStop)
	mux.HandleFunc("/api/reload", a.handleReload)
	mux.HandleFunc("/api/cursor", a.handleCursor)
  mux.HandleFunc("/api/capture", a.handleCapture)
	mux.HandleFunc("/api/status", a.handleStatus)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}

	server := &http.Server{Handler: mux}
	a.server = server
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Printf("http server: %v", err)
		}
	}()

	shutdown := func() {
		_ = server.Shutdown(context.Background())
	}
	return "http://" + listener.Addr().String(), shutdown, nil
}

func (a *app) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(indexHTML))
}

func (a *app) handleState(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		a.mu.Lock()
		settings := a.settings
		a.mu.Unlock()
		writeJSON(w, settings)
	case http.MethodPost:
		var settings config.Settings
		if err := json.NewDecoder(r.Body).Decode(&settings); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := a.replaceSettings(settings); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]string{"status": "saved"})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *app) handleStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := a.startRunner(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	a.setStatus("Running")
	writeJSON(w, map[string]string{"status": "running"})
}

func (a *app) handleStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	a.stopRunner()
	a.setStatus("Stopped")
	writeJSON(w, map[string]string{"status": "stopped"})
}

func (a *app) handleReload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := a.reloadConfig(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]string{"status": "reloaded"})
}

func (a *app) handleCursor(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	x, y, err := a.driver.CursorPosition()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]int{"x": x, "y": y})
}

func (a *app) handleCapture(w http.ResponseWriter, r *http.Request) {
  if r.Method != http.MethodPost {
    http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
    return
  }
  // capture next left click (30s timeout)
  x, y, err := a.driver.CaptureClick(30 * time.Second)
  if err != nil {
    http.Error(w, err.Error(), http.StatusInternalServerError)
    return
  }
  writeJSON(w, map[string]int{"x": x, "y": y})
}

func (a *app) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, map[string]any{
		"running": a.runner.Running(),
		"status":  a.getStatus(),
	})
}

func (a *app) replaceSettings(settings config.Settings) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	willRestart := a.runner.Running()
	if willRestart {
		a.runner.Stop()
	}
	a.mu.Lock()
	a.settings = settings
	if err := config.Save(a.configPath, a.settings); err != nil {
		a.mu.Unlock()
		return err
	}
	a.mu.Unlock()
	if willRestart {
		return a.runner.Start(settings)
	}
	return nil
}

func (a *app) reloadConfig() error {
	settings, err := config.Load(a.configPath)
	if err != nil {
		return err
	}
	return a.replaceSettings(settings)
}

func (a *app) startRunner() error {
	a.mu.Lock()
	settings := a.settings
	a.mu.Unlock()
	if err := settings.Validate(); err != nil {
		return err
	}
	return a.runner.Start(settings)
}

func (a *app) stopRunner() {
	if a.runner.Running() {
		a.runner.Stop()
	}
}

func (a *app) setStatus(value string) {
	a.mu.Lock()
	a.status = value
	a.mu.Unlock()
}

func (a *app) getStatus() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.status
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(value)
}

func openBrowser(url string) error {
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

const indexHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Auto Clicker Editor</title>
  <style>
    :root { color-scheme: dark; --bg:#0f172a; --panel:#111827; --card:#1f2937; --line:#334155; --text:#e5e7eb; --muted:#94a3b8; --accent:#38bdf8; --good:#22c55e; --bad:#ef4444; }
    * { box-sizing: border-box; }
    body { margin:0; font-family: Segoe UI, Arial, sans-serif; background: linear-gradient(180deg, #020617 0%, var(--bg) 100%); color:var(--text); }
    header { padding:20px 24px; border-bottom:1px solid var(--line); background: rgba(15, 23, 42, 0.95); position: sticky; top: 0; z-index: 5; }
    h1 { margin:0 0 6px; font-size: 22px; }
    .sub { color: var(--muted); font-size: 13px; }
    .wrap { display:grid; grid-template-columns: 320px 1fr; gap:16px; padding:16px; }
    .panel { background: rgba(17,24,39,0.92); border:1px solid var(--line); border-radius:16px; padding:16px; box-shadow:0 8px 32px rgba(0,0,0,.25); }
    .toolbar { display:flex; flex-wrap:wrap; gap:8px; margin-bottom:12px; }
    button { border:0; border-radius:12px; padding:10px 14px; color:white; cursor:pointer; background:#334155; font-weight:600; }
    button.primary { background: var(--accent); color:#08121f; }
    button.good { background: var(--good); }
    button.bad { background: var(--bad); }
    button.ghost { background: transparent; border:1px solid var(--line); }
    button:disabled { opacity:.5; cursor:not-allowed; }
    input, select { width:100%; padding:9px 10px; border-radius:10px; border:1px solid var(--line); background:#0b1220; color:var(--text); }
    label { display:block; font-size:12px; color:var(--muted); margin-bottom:6px; }
    .grid { display:grid; gap:10px; }
    .two { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .three { grid-template-columns: repeat(3, minmax(0, 1fr)); }
    .section-title { display:flex; align-items:center; justify-content:space-between; gap:12px; margin-bottom:10px; }
    .section-title h2 { margin:0; font-size:16px; }
    .list { display:flex; flex-direction:column; gap:10px; min-height: 120px; }
    .card { background: var(--card); border:1px solid var(--line); border-radius:14px; padding:12px; }
    .card.dragging { opacity: .45; }
    .card-head { display:flex; align-items:center; gap:8px; margin-bottom:10px; }
    .handle { cursor:grab; user-select:none; font-size:18px; color: var(--muted); padding:2px 6px; }
    .badge { font-size:11px; color:#08121f; background:#a5f3fc; padding:3px 8px; border-radius:999px; font-weight:700; }
    .small { font-size:12px; color: var(--muted); }
    .muted { color: var(--muted); }
    .actions { display:flex; gap:8px; flex-wrap:wrap; margin-top:10px; }
    .footer { display:flex; justify-content:space-between; gap:12px; align-items:center; margin-top:12px; flex-wrap:wrap; }
    .status { font-size:12px; color: var(--muted); }
    .split { display:flex; gap:8px; flex-wrap:wrap; }
    .error { color:#fecaca; }
    .empty { padding: 22px; border: 1px dashed var(--line); border-radius: 14px; color: var(--muted); text-align: center; }
    .inline { display:flex; gap:8px; align-items:center; }
    .inline > * { flex: 1; }
    .hidden { display:none; }
  </style>
</head>
<body>
  <header>
    <h1>Auto Clicker Editor</h1>
    <div class="sub">Create mouse clicks and key presses, drag to reorder, then run the sequence locally on Windows.</div>
  </header>

  <div class="wrap">
    <div class="panel">
      <div class="section-title"><h2>Controls</h2><span id="stateBadge" class="badge">Loading</span></div>
      <div class="toolbar">
        <button class="primary" id="runBtn">Run</button>
        <button class="bad" id="stopBtn">Stop</button>
        <button class="ghost" id="reloadBtn">Reload File</button>
        <button class="ghost" id="saveBtn">Save</button>
      </div>
      <div class="grid" style="margin-top:10px;">
        <div>
          <label>Sequence loops</label>
          <select id="sequenceLoop">
            <option value="true">Yes</option>
            <option value="false">No</option>
          </select>
        </div>
        <div>
          <label>Loop delay (ms)</label>
          <input id="loopDelayMS" type="number" min="0" step="1" value="0">
        </div>
      </div>
      <p class="status" id="statusLine">Ready.</p>
      <p class="small">Hotkeys: F6 start/stop, F8 reload config, F9 quit.</p>
    </div>

    <div class="panel">
      <div class="section-title">
        <h2>Action Sequence</h2>
        <div class="split">
          <button class="ghost" id="addMouseBtn">Add Mouse Click</button>
          <button class="ghost" id="addKeyBtn">Add Key Press</button>
        </div>
      </div>
      <div id="list" class="list"></div>
      <div class="footer">
        <div class="small">Drag cards to reorder. Editing saves automatically.</div>
        <div class="small" id="countLine"></div>
      </div>
    </div>
  </div>

  <template id="cardTemplate">
    <div class="card" draggable="true">
      <div class="card-head">
        <div class="handle" title="Drag to reorder">☰</div>
        <span class="badge type-badge">Mouse</span>
        <div class="small title">Action</div>
      </div>
      <div class="grid action-fields"></div>
      <div class="actions">
        <button class="ghost capture-btn">Use Cursor</button>
        <button class="ghost duplicate-btn">Duplicate</button>
        <button class="bad delete-btn">Delete</button>
      </div>
    </div>
  </template>

  <script>
    const app = {
      settings: null,
      running: false,
      dragIndex: null,
      saveTimer: null,
    };

    const list = document.getElementById('list');
    const statusLine = document.getElementById('statusLine');
    const stateBadge = document.getElementById('stateBadge');
    const countLine = document.getElementById('countLine');

    const form = {
      sequenceLoop: document.getElementById('sequenceLoop'),
      loopDelayMS: document.getElementById('loopDelayMS'),
      runBtn: document.getElementById('runBtn'),
      stopBtn: document.getElementById('stopBtn'),
      reloadBtn: document.getElementById('reloadBtn'),
      saveBtn: document.getElementById('saveBtn'),
      addMouseBtn: document.getElementById('addMouseBtn'),
      addKeyBtn: document.getElementById('addKeyBtn'),
    };

    function setStatus(message, isError = false) {
      statusLine.textContent = message;
      statusLine.className = isError ? 'status error' : 'status';
    }

    function setBadge(running) {
      stateBadge.textContent = running ? 'Running' : 'Stopped';
      stateBadge.style.background = running ? 'var(--good)' : '#a5f3fc';
    }

    function defaultMouseAction() {
      return { type: 'mouse', x: 0, y: 0, button: 'left', double_click: false, delay_ms: 0 };
    }

    function defaultKeyAction() {
      return { type: 'key', key: 'A', delay_ms: 0 };
    }

    function syncTopFields() {
      if (!app.settings) return;
      app.settings.sequence_loop = form.sequenceLoop.value === 'true';
      app.settings.loop_delay_ms = Number(form.loopDelayMS.value || 0);
    }

    function applyTopFields() {
      form.sequenceLoop.value = app.settings.sequence_loop ? 'true' : 'false';
      form.loopDelayMS.value = app.settings.loop_delay_ms ?? 0;
    }

    async function fetchJSON(url, options) {
      const response = await fetch(url, options);
      const text = await response.text();
      if (!response.ok) throw new Error(text || response.statusText);
      return text ? JSON.parse(text) : null;
    }

    async function loadState() {
      app.settings = await fetchJSON('/api/state');
      if (!app.settings.actions) app.settings.actions = [];
      applyTopFields();
      await loadStatus();
      render();
    }

    async function loadStatus() {
      const status = await fetchJSON('/api/status');
      app.running = !!status.running;
      setBadge(app.running);
      setStatus(status.status || (app.running ? 'Running' : 'Ready'));
    }

    function scheduleSave() {
      clearTimeout(app.saveTimer);
      app.saveTimer = setTimeout(saveState, 120);
    }

    async function saveState() {
      syncTopFields();
      try {
        await fetchJSON('/api/state', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(app.settings) });
        setStatus('Saved');
        await loadStatus();
      } catch (error) {
        setStatus(error.message, true);
      }
    }

    async function startSequence() {
      syncTopFields();
      try {
        await fetchJSON('/api/start', { method: 'POST' });
        await loadStatus();
      } catch (error) {
        setStatus(error.message, true);
      }
    }

    async function stopSequence() {
      try {
        await fetchJSON('/api/stop', { method: 'POST' });
        await loadStatus();
      } catch (error) {
        setStatus(error.message, true);
      }
    }

    async function reloadFile() {
      try {
        await fetchJSON('/api/reload', { method: 'POST' });
        await loadState();
      } catch (error) {
        setStatus(error.message, true);
      }
    }

    function makeField(labelText, child) {
      const wrap = document.createElement('div');
      const label = document.createElement('label');
      label.textContent = labelText;
      wrap.appendChild(label);
      wrap.appendChild(child);
      return wrap;
    }

    function renderAction(action, index) {
      const template = document.getElementById('cardTemplate');
      const node = template.content.firstElementChild.cloneNode(true);
      const badge = node.querySelector('.type-badge');
      const title = node.querySelector('.title');
      const fields = node.querySelector('.action-fields');
      const captureBtn = node.querySelector('.capture-btn');
      const duplicateBtn = node.querySelector('.duplicate-btn');
      const deleteBtn = node.querySelector('.delete-btn');

      const kindSelect = document.createElement('select');
      kindSelect.innerHTML = '<option value="mouse">Mouse Click</option><option value="key">Key Press</option>';
      kindSelect.value = action.type || 'mouse';

      const mouseFields = document.createElement('div');
      mouseFields.className = 'grid two';
      mouseFields.appendChild(makeField('X', inputNumber(action.x ?? 0, value => action.x = value)));
      mouseFields.appendChild(makeField('Y', inputNumber(action.y ?? 0, value => action.y = value)));
      mouseFields.appendChild(makeField('Button', inputSelect(['left', 'right', 'middle'], action.button || 'left', value => action.button = value)));
      mouseFields.appendChild(makeField('Double click', inputCheckbox(!!action.double_click, value => action.double_click = value)));

      const keyFields = document.createElement('div');
      keyFields.className = 'grid';
      keyFields.appendChild(makeField('Key', inputText(action.key || 'A', value => action.key = value)));

      const delayFields = document.createElement('div');
      delayFields.className = 'grid';
      delayFields.appendChild(makeField('Delay after action (ms)', inputNumber(action.delay_ms ?? 0, value => action.delay_ms = value)));

      const kindField = makeField('Type', kindSelect);
      fields.appendChild(kindField);
      fields.appendChild(mouseFields);
      fields.appendChild(keyFields);
      fields.appendChild(delayFields);

      function refreshVisibility() {
        const isMouse = action.type === 'mouse';
        badge.textContent = isMouse ? 'Mouse' : 'Key';
        title.textContent = isMouse ? 'Mouse action #' + (index + 1) : 'Key action #' + (index + 1);
        mouseFields.classList.toggle('hidden', !isMouse);
        keyFields.classList.toggle('hidden', isMouse);
      }

      kindSelect.addEventListener('change', async () => {
        action.type = kindSelect.value;
        if (action.type === 'mouse') {
          action.button = action.button || 'left';
          if (action.x == null) action.x = 0;
          if (action.y == null) action.y = 0;
        } else {
          action.key = action.key || 'A';
        }
        refreshVisibility();
        render();
        scheduleSave();
      });

      node.draggable = true;
      node.addEventListener('dragstart', event => {
        app.dragIndex = index;
        node.classList.add('dragging');
        event.dataTransfer.effectAllowed = 'move';
        event.dataTransfer.setData('text/plain', String(index));
      });
      node.addEventListener('dragend', () => node.classList.remove('dragging'));
      node.addEventListener('dragover', event => event.preventDefault());
      node.addEventListener('drop', event => {
        event.preventDefault();
        const from = Number(event.dataTransfer.getData('text/plain'));
        const to = index;
        if (!Number.isNaN(from) && from !== to) {
          const item = app.settings.actions.splice(from, 1)[0];
          app.settings.actions.splice(to, 0, item);
          render();
          scheduleSave();
        }
      });

      captureBtn.addEventListener('click', async () => {
        // Show overlay instructions and call the capture endpoint which waits
        // for the next left click anywhere on the system (backend polling).
        const overlay = document.createElement('div');
        overlay.style.position = 'fixed';
        overlay.style.inset = '0';
        overlay.style.background = 'rgba(0,0,0,0.25)';
        overlay.style.backdropFilter = 'blur(2px)';
        overlay.style.zIndex = '9999';
        overlay.style.display = 'flex';
        overlay.style.alignItems = 'center';
        overlay.style.justifyContent = 'center';
        const box = document.createElement('div');
        box.style.background = 'rgba(17,24,39,0.95)';
        box.style.border = '1px solid rgba(51,65,85,0.9)';
        box.style.color = 'white';
        box.style.padding = '20px 28px';
        box.style.borderRadius = '12px';
        box.style.fontSize = '16px';
        box.style.maxWidth = '720px';
        box.style.textAlign = 'center';
        box.textContent = 'Click anywhere on your screen to capture coordinates. Press Esc to cancel.';
        overlay.appendChild(box);
        document.body.appendChild(overlay);

        const controller = new AbortController();
        const sig = controller.signal;
        function cleanup() {
          document.body.removeChild(overlay);
          window.removeEventListener('keydown', onKey);
        }
        function onKey(e) {
          if (e.key === 'Escape') {
            controller.abort();
          }
        }
        window.addEventListener('keydown', onKey);

        try {
          const response = await fetch('/api/capture', { method: 'POST', signal: sig });
          if (!response.ok) {
            const txt = await response.text();
            throw new Error(txt || response.statusText);
          }
          const cursor = await response.json();
          action.x = cursor.x;
          action.y = cursor.y;
          render();
          scheduleSave();
        } catch (err) {
          if (err.name === 'AbortError') {
            setStatus('Capture cancelled');
          } else {
            setStatus(err.message || String(err), true);
          }
        } finally {
          cleanup();
        }
      });

      duplicateBtn.addEventListener('click', () => {
        app.settings.actions.splice(index + 1, 0, JSON.parse(JSON.stringify(action)));
        render();
        scheduleSave();
      });

      deleteBtn.addEventListener('click', () => {
        app.settings.actions.splice(index, 1);
        render();
        scheduleSave();
      });

      Array.from(fields.querySelectorAll('input')).concat(Array.from(fields.querySelectorAll('select'))).forEach(control => {
        control.addEventListener('input', () => {
          scheduleSave();
        });
        control.addEventListener('change', () => {
          scheduleSave();
        });
      });

      refreshVisibility();
      return node;
    }

    function inputNumber(value, onChange) {
      const input = document.createElement('input');
      input.type = 'number';
      input.step = '1';
      input.value = Number.isFinite(value) ? String(value) : '0';
      input.addEventListener('input', () => onChange(Number(input.value || 0)));
      return input;
    }

    function inputText(value, onChange) {
      const input = document.createElement('input');
      input.type = 'text';
      input.value = value || '';
      input.addEventListener('input', () => onChange(input.value));
      return input;
    }

    function inputSelect(values, selected, onChange) {
      const select = document.createElement('select');
      values.forEach(value => {
        const option = document.createElement('option');
        option.value = value;
        option.textContent = value;
        select.appendChild(option);
      });
      select.value = selected || values[0];
      select.addEventListener('change', () => onChange(select.value));
      return select;
    }

    function inputCheckbox(value, onChange) {
      const input = document.createElement('input');
      input.type = 'checkbox';
      input.checked = !!value;
      input.addEventListener('change', () => onChange(input.checked));
      return input;
    }

    function render() {
      if (!app.settings) return;
      syncTopFields();
      list.innerHTML = '';
      if (!app.settings.actions.length) {
        const empty = document.createElement('div');
        empty.className = 'empty';
        empty.textContent = 'No actions yet. Add a mouse click or key press to start building your sequence.';
        list.appendChild(empty);
      } else {
        app.settings.actions.forEach((action, index) => {
          const card = renderAction(action, index);
          list.appendChild(card);
        });
      }
      countLine.textContent = String(app.settings.actions.length) + ' action' + (app.settings.actions.length === 1 ? '' : 's');
      setBadge(app.running);
    }

    form.sequenceLoop.addEventListener('change', () => { syncTopFields(); scheduleSave(); });
    form.loopDelayMS.addEventListener('input', () => { syncTopFields(); scheduleSave(); });
    form.runBtn.addEventListener('click', startSequence);
    form.stopBtn.addEventListener('click', stopSequence);
    form.reloadBtn.addEventListener('click', reloadFile);
    form.saveBtn.addEventListener('click', saveState);
    form.addMouseBtn.addEventListener('click', async () => {
      const action = defaultMouseAction();
      try {
        const cursor = await fetchJSON('/api/cursor');
        action.x = cursor.x;
        action.y = cursor.y;
      } catch (_) {}
      app.settings.actions.push(action);
      render();
      scheduleSave();
    });
    form.addKeyBtn.addEventListener('click', () => {
      app.settings.actions.push(defaultKeyAction());
      render();
      scheduleSave();
    });

    setInterval(loadStatus, 1500);
    loadState().catch(error => setStatus(error.message, true));
  </script>
</body>
</html>`
