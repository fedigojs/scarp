import { mount } from "svelte";
import "./app.css";
import "./lib/ui/dialog.css";
import App from "./App.svelte";
import ToolWindowApp from "./ToolWindowApp.svelte";
import { WINDOW_TOOLS } from "./lib/state/toolWindows";

// A tool window (a bottom tool in its own native window) loads the same page with ?toolwindow=.
const param = new URLSearchParams(window.location.search).get("toolwindow");
const tool = WINDOW_TOOLS.find((t) => t === param);
const target = document.getElementById("app")!;
if (tool) {
  mount(ToolWindowApp, { target, props: { tool } });
} else {
  mount(App, { target });
}
