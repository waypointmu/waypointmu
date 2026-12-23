# Form dialogs: `wpmu.dialog.form`

A general modal form that a script (JavaScript or Lua) describes and the client shows. It is what `wpmu.pkg.settings.open` is built on. It is the GUI's counterpart of the terminal client's form boxes (`wpmu`, `internal/client/dialog.go`).

```js
const r = await wpmu.dialog.form({
  id: "greet",                       // optional; names the form for update() and close()
  title: "Greeting",
  description: "Shown above the fields.",
  fields: [
    { id: "name", kind: "text", label: "Name", value: "Ana", required: true, pattern: "^[A-Za-z]+$", patternMessage: "Letters only" },
    { id: "pw", kind: "password", label: "Password" },
    { id: "n", kind: "number", label: "Times", min: 1, max: 5, value: 2 },
    { id: "loud", kind: "check", label: "Loud" },
    { id: "mode", kind: "choice", label: "Mode", options: ["a", { value: "b", label: "Bee" }] },
    { id: "tags", kind: "list", label: "Tags", options: ["x", "y"], value: ["x"] },
    { id: "ink", kind: "color", label: "Ink", value: "#ff8800" },
    { kind: "separator" }, { kind: "label", label: "Some words" },
  ],
  buttons: [{ id: "ok", label: "Say it", default: true }, { id: "cancel", label: "Cancel", cancel: true },
            { id: "more", label: "More...", keepOpen: true }],
  onChange: (values, fieldId) => ({ errors: { name: values.name === "x" ? "not x" : "" } }),
});
// r = { button: "ok", values: { name, pw, n, loud, mode, tags, ink }, cancelled: false }
```

Lua: `wpmu.dialog.form(spec, function(r) ... end)` (without the function the call waits for the answer, in the script's own body only); `spec.onChange = function(values, fieldId)`. cairn: `cairn.dialog.form(spec)` (a promise in JavaScript), `cairn.dialog.updateForm(id, patch)` / `closeForm(id)` (Lua: `update_form`, `close_form`).

## Spec

* `title` (200), `description` (4000), `fields` (60), `buttons` (8; default OK and Cancel).
* A field has `id` (letters, digits, `_.:-`, unique; a `label` or `separator` needs none), `kind`, `label`, `hint` (short text under the field), `help`, `value`, and by kind: `options` (choice, list: text or `{value, label}`), `min` and `max` (number), `pattern` (a regular expression) and `patternMessage`, `required`, `disabled`. Kinds: `section` (a heading that groups the fields after it), `range`, `preview`, `text`, `password`, `number`, `textarea`, `check`, `choice`, `list` (several options; the value is a list of values), `color` (`#rrggbb`), `label`, `separator`, `button` (a button in the form; pressing it calls `onChange` with its id).
* `range` is a slider: `min` and `max` (required, `min` below `max`), `step` (default 1), `unit` (shown after the value, such as `px`), `showValue` (default true) and `marks` (`[{value, label}]`, at most 12, between min and max). A value near a mark snaps to it; the marks are also buttons under the slider, so the named values can be picked from the keyboard. The arrow keys, PageUp/PageDown and Home/End move the slider; each change is a live `onChange`. The value shown is `30 px (Normal)` when it sits on a mark.
* `preview` is a sample the script fills and updates with `update(id, {fields: {previewId: {items, height, variant, density, fill, wrap}}})` (or by returning the same from `onChange`). It is drawn with the shell's own slot row, so it looks exactly like the bar or button row that `wpmu.ui.bar.set` makes: `items` is the same item spec (buttons with `label`, `icon`, `role`, `hue`, `group`, dividers and spacers), `height` 22 to 60 px or a `density` (compact, normal, comfortable, touch), `variant` `blocks` or `pills`. It is only a picture: clicks do nothing. It has no value. Use it for a theme, colour or row-height preview.
* `section` has a `label` and no value. With a wide dialog the fields flow in two columns; sections, ranges, previews, text areas and lists take the full width. A check box shows its label and the box on one row with the hint under it in small muted text.
* `spec.package` (a package id) makes the window title the dialog "<package title> settings" when `title` contains the id (`pkg.settings.open` does this); "From <package>" stays as a small subtitle. Buttons are drawn with the default (primary) button last, on the right.
* A button has `id`, `label`, `default` (Enter), `cancel` (Esc), `keepOpen` (pressing it calls `onChange(values, buttonId)` and leaves the dialog open).
* `values` gives initial values by field id over the fields' own.

## While it is open

`onChange(values, fieldId)` runs for each change (and each `keepOpen` button), on the engine's loop. It may return `{values, errors, fields, message}`: `values` replaces field values, `errors` maps a field id to a message (`""` clears it), `fields` maps a field id to `{label, hint, help, options, disabled}`, `message` shows a line in the dialog. `wpmu.dialog.form.update(id, patch)` does the same from elsewhere, and `wpmu.dialog.form.close(id)` ends the dialog (the call answers `cancelled: true`). Fields are also checked in the window (required, min, max, pattern); a button that is not `cancel` or `keepOpen` does not close the dialog while a field is wrong.

## Rules

* No permission: a package opens its own dialogs. The dialog frame always says `From <package>` so a script cannot pass one off as the client's. At most 4 open at once and 30 opened a minute per package; a form whose `id` is already open is refused (`pkg.settings.open` leaves the open one).
* Forms close when the package unloads. Esc cancels; the dialog is keyboard operable (Tab order, Enter on the default button, a focus trap).
* A client without form dialogs makes the call fail with `dialog.form is not available in this client`; packages should fall back (`wpmu.dialog.form` throws, Lua returns `nil, message`). The terminal client (`wpmu`) can draw the same spec with its form engine (text, password, check, choice, list and buttons map one to one; number is text with a check, textarea a multi-line text, color text with a pattern); it pins an older engine, so for now it answers `unavailable`.
* TinyFugue has no form builder here (the terminal client has none either): TF reaches the client's own windows by name with `/wpmu_dialog` (`/wpmu_dialog package-settings <package id>`).

## Package settings

`wpmu.pkg.settings.open([packageId])` shows the form of a package's manifest `settings` (one field per setting, a whole-number setting with a min and a max as a slider, per-world values as the package's settings are, validated by the schema, applied as they change, with *Reset to defaults* and *Open in Package Manager*). A package may open its own freely; another package's needs `ui:client`. The remote control's `open_dialog` takes `package-settings://<package id>`.

## How the window is told (client authors)

Events to the window: `form` `{id, owner, world, spec, values}`, `form-update` `{id, values?, errors?, fields?, message?}`, `form-close` `{id}`. The window answers with activations on the tree `wpmu-form`, value `{id, event: "change", field, values}` or `{id, event: "close", button, values, cancelled}`.
