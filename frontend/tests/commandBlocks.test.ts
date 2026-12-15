import { describe, expect, it } from "vitest";
import { Terminal } from "@xterm/headless";
import {
  CommandBlocks,
  decodeCommandLine,
  type BlockTerminal,
} from "../src/lib/terminal/commandBlocks";

const A = "\x1b]133;A\x07";
const B = "\x1b]133;B\x07";
const C = (cmd?: string) => `\x1b]133;C${cmd === undefined ? "" : `;cmdline_url=${cmd}`}\x07`;
const D = (code: number) => `\x1b]133;D;${code}\x07`;

function setup(cols = 40, rows = 10, scrollback = 1000) {
  const term = new Terminal({ cols, rows, scrollback, allowProposedApi: true });
  const blocks = new CommandBlocks(term as unknown as BlockTerminal);
  const write = (s: string) => new Promise<void>((r) => term.write(s, r));
  return { term, blocks, write };
}

/** What zsh with the integration prints for one command. */
function zshRun(cmd: string, output: string, code = 0) {
  return `${A}% ${cmd}\r\n${C(encodeURIComponent(cmd))}${output}${D(code)}`;
}

describe("command blocks", () => {
  it("splits commands and keeps each output, exit code and command line", async () => {
    const { blocks, write } = setup();
    await write(zshRun("ls", "a.txt\r\nb.txt\r\n"));
    await write(zshRun("false", "", 1));
    await write(`${A}% `);
    const cmds = blocks.commands();
    expect(cmds.map((b) => blocks.commandText(b))).toEqual(["ls", "false"]);
    expect(blocks.outputText(cmds[0])).toBe("a.txt\nb.txt");
    expect(blocks.outputText(cmds[1])).toBe("");
    expect(cmds.map((b) => b.exitCode)).toEqual([0, 1]);
    expect(blocks.allText(cmds[0])).toBe("% ls\na.txt\nb.txt");
  });

  it("reads marks split across writes at any byte", async () => {
    const stream = zshRun("echo hi", "hi\r\n") + zshRun("git status", "clean\r\n", 3) + A;
    for (let cut = 1; cut < stream.length; cut += 3) {
      const { blocks, write } = setup();
      await write(stream.slice(0, cut));
      await write(stream.slice(cut));
      const cmds = blocks.commands();
      expect(
        cmds.map((b) => b.command),
        `cut at ${cut}`,
      ).toEqual(["echo hi", "git status"]);
      expect(blocks.outputText(cmds[1]), `cut at ${cut}`).toBe("clean");
      expect(cmds[1].exitCode).toBe(3);
    }
  });

  it("does not copy zsh's end-of-line mark after output without a final newline", async () => {
    const { blocks, write } = setup();
    // printf x leaves the cursor mid-line. zsh prints an inverse "%" there and moves to a new
    // line (PROMPT_SP) before its precmd hooks send the end mark.
    const sp = `\x1b[1m\x1b[7m%\x1b[27m\x1b[1m\x1b[0m${" ".repeat(39)}\r \r`;
    await write(`${A}% printf x\r\n${C("printf%20x")}x${sp}${D(0)}${A}% `);
    expect(blocks.outputText(blocks.commands()[0])).toBe("x");
    // A real "%" at the end of output stays.
    await write(`echo 100%\r\n${C("echo%20100%25")}100%\r\n${D(0)}${A}% `);
    expect(blocks.outputText(blocks.commands()[1])).toBe("100%");
  });

  it("cuts the output where the end mark was sent mid-line", async () => {
    const { blocks, write } = setup();
    await write(`${A}% printf x\r\n${C("printf%20x")}x${D(0)}\x1b[7m%\x1b[27m   \r\n${A}% `);
    expect(blocks.outputText(blocks.commands()[0])).toBe("x");
  });

  it("joins soft-wrapped output lines back into one", async () => {
    const { blocks, write } = setup(10);
    const long = "0123456789abcdefghij-end";
    await write(zshRun("cat f", `${long}\r\nnext\r\n`));
    expect(blocks.outputText(blocks.commands()[0])).toBe(`${long}\nnext`);
  });

  it("ignores marks from a shell inside a full-screen program", async () => {
    const { blocks, write } = setup();
    await write(`${A}% vim\r\n${C("vim")}`);
    await write(`\x1b[?1049h${A}${C("nested")}${D(5)}~\r\n~\r\n\x1b[?1049l`);
    await write(`${D(0)}${A}% `);
    const cmds = blocks.commands();
    expect(cmds).toHaveLength(1);
    expect(cmds[0].command).toBe("vim");
    expect(cmds[0].exitCode).toBe(0);
  });

  it("drops a prompt where nothing ran (empty Enter, Ctrl+C)", async () => {
    const { blocks, write } = setup();
    await write(`${A}% \r\n${A}% ^C\r\n${A}% `);
    expect(blocks.commands()).toHaveLength(0);
    expect(blocks.blocks).toHaveLength(1);
  });

  it("drops blocks whose lines left the scrollback", async () => {
    const { blocks, write } = setup(40, 5, 10);
    await write(zshRun("first", "1\r\n"));
    for (let i = 0; i < 30; i++) await write(zshRun(`c${i}`, "out\r\n"));
    const cmds = blocks.commands();
    expect(cmds.some((b) => b.command === "first")).toBe(false);
    for (const b of cmds) expect(b.prompt.line).toBeGreaterThanOrEqual(0);
    expect(blocks.outputText(cmds[cmds.length - 1])).toBe("out");
  });

  it("drops blocks on `clear` and keeps working afterwards", async () => {
    const { blocks, write } = setup(40, 5);
    for (let i = 0; i < 10; i++) await write(zshRun(`c${i}`, "out\r\n"));
    // What `clear` prints: home, erase screen, erase scrollback.
    await write(`${A}% clear\r\n${C("clear")}\x1b[H\x1b[2J\x1b[3J`);
    expect(blocks.commands()).toHaveLength(0);
    await write(`${D(0)}${A}% echo after\r\n${C("echo after")}after\r\n${D(0)}${A}% `);
    const cmds = blocks.commands();
    expect(cmds.map((b) => b.command)).toEqual(["echo after"]);
    expect(blocks.outputText(cmds[0])).toBe("after");
  });

  it("a command whose prompt mark was lost still becomes a block", async () => {
    const { blocks, write } = setup();
    await write(zshRun("one", "1\r\n"));
    blocks.reset(); // ⌘K
    await write(`${C("two")}2\r\n${D(4)}${A}% `);
    const cmds = blocks.commands();
    expect(cmds.map((b) => [b.command, b.exitCode])).toEqual([["two", 4]]);
    expect(blocks.outputText(cmds[0])).toBe("2");
  });

  it("reads the command from the screen when the shell didn't send it (bash, not in history)", async () => {
    const { blocks, write } = setup();
    await write(`${A}user@host:~$ ${B} secret-cmd --flag\r\n${C()}done\r\n${D(0)}${A}$ `);
    const b = blocks.commands()[0];
    expect(blocks.commandText(b)).toBe("secret-cmd --flag");
    expect(blocks.outputText(b)).toBe("done");
  });

  it("finds the block under a line and steps between commands", async () => {
    const { blocks, write } = setup();
    await write(zshRun("one", "1\r\n1\r\n"));
    await write(zshRun("two", "2\r\n"));
    await write(`${A}% `);
    const [one, two] = blocks.commands();
    expect(blocks.blockAt(one.prompt.line + 2)).toBe(one);
    expect(blocks.blockAt(two.prompt.line)).toBe(two);
    expect(blocks.neighbor(two.prompt.line, -1)).toBe(one);
    expect(blocks.neighbor(one.prompt.line, 1)).toBe(two);
    expect(blocks.neighbor(two.prompt.line, 1)).toBeUndefined();
  });

  it("decodes command lines, including a stray %", () => {
    expect(decodeCommandLine("echo%20'a%3Bb%25'")).toBe("echo 'a;b%'");
    expect(decodeCommandLine("echo Привет")).toBe("echo Привет");
    expect(decodeCommandLine("printf 100%")).toBe("printf 100%");
    expect(decodeCommandLine("a%0Ab")).toBe("a\nb");
  });
});
