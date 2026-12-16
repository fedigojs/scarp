import { mount } from "svelte";
import "./app.css";
import "./lib/ui/dialog.css";
import App from "./App.svelte";
import ToolWindowApp from "./ToolWindowApp.svelte";
import { SHARED_WINDOW, WINDOW_TOOLS } from "./lib/state/toolWindows";
import { installNoAutocorrect } from "./lib/ui/noAutocorrect";

installNoAutocorrect(document);

// A tool window (bottom tools in their own native window) loads the same page with
// ?toolwindow=<tool>, or ?toolwindow=tools for the shared Tools Window.
const param = new URLSearchParams(window.location.search).get("toolwindow");
const windowKey = param === SHARED_WINDOW ? param : WINDOW_TOOLS.find((t) => t === param);
const target = document.getElementById("app")!;
if (windowKey) {
  mount(ToolWindowApp, { target, props: { windowKey } });
} else {
  mount(App, { target });
}
