# Auto Clicker for Windows

A lightweight, open-source auto clicker and macro editor written in Go for Windows.

## What it does

- Opens a local browser-based UI for building action sequences
- Supports mouse clicks at chosen coordinates
- Supports keyboard presses and key combinations like `Ctrl+Shift+S`
- Lets you drag and drop actions to reorder them
- Captures the current cursor position into a mouse action
- Saves and reloads a JSON config file
- Runs the sequence with global hotkeys

## Hotkeys

- `F6` start or stop the current sequence
- `F8` reload the config file from disk
- `F9` quit the app

## UI

When you launch the app, it starts a local server and opens your browser automatically.

From the UI you can:

- Add mouse click actions
- Add key press actions
- Edit coordinates, buttons, keys, and delays
- Drag cards to reorder the sequence
- Use the current cursor position for a mouse action
- Loop the full sequence or run it once

## Config file

The config is stored at `%APPDATA%\\AutoClicker\\config.json` by default.

You can override it with `-config` or set `AUTOCLICKER_CONFIG`.

Example:

```json
{
  "version": 1,
  "sequence_loop": true,
  "loop_delay_ms": 0,
  "actions": [
    {
      "type": "mouse",
      "x": 640,
      "y": 360,
      "button": "left",
      "double_click": false,
      "delay_ms": 100
    },
    {
      "type": "key",
      "key": "Ctrl+Shift+S",
      "delay_ms": 250
    }
  ],
  "toggle_hotkey": "F6",
  "reload_hotkey": "F8",
  "quit_hotkey": "F9"
}
```

## Direct download
https://github.com/nandeeshbhatrai/Auto-clicker-pro/releases

## Build

```bash
go build ./cmd/autoclicker
```

## Run

```bash
autoclicker.exe
```

To start the server without opening a browser:

```bash
autoclicker.exe -no-browser
```

## Notes

- The app is Windows-only.
- Keyboard actions accept the same `Ctrl`, `Alt`, `Shift`, `Win`, `F1`-`F12`, and single-key syntax used by the hotkey parser.
