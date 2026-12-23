<script lang="ts">
  // Table side of a CSV/TSV tab. It shows the text of the tab, unsaved edits included.
  import { untrack } from "svelte";
  import TableGrid from "./TableGrid.svelte";
  import { detectDelimiter, parseDelimited } from "./tableData";

  interface Props {
    filePath: string;
    source: string;
  }

  let { filePath, source }: Props = $props();

  // Longer texts are parsed only when typing pauses.
  const PARSE_AT_ONCE = 200_000;

  function parse(text: string): string[][] {
    return parseDelimited(text, detectDelimiter(text, filePath));
  }

  let rows = $state.raw<string[][]>(untrack(() => parse(source)));
  let shown = untrack(() => source);

  $effect(() => {
    const text = source;
    if (text === shown) return;
    const update = () => {
      shown = text;
      rows = parse(text);
    };
    if (text.length <= PARSE_AT_ONCE) {
      update();
      return;
    }
    const timer = setTimeout(update, 300);
    return () => clearTimeout(timer);
  });
</script>

<TableGrid {rows} headerRow={true} />
