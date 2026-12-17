// The manifest asks for fs:write, so every run names the folder it may write (--allow comes before the package):
// wpmu --pkg --allow fs:write:./out ./examples/cli/shout write note.txt some text   (writes ./out/note.txt)
// wpmu --pkg --allow fs:write:./out ./examples/cli/shout count < file
// wpmu --pkg --allow fs:write:./out ./examples/cli/shout hello there                (no command hello: the default runs with all the arguments)
// wpmu --pkg ./examples/cli/shout --help
export async function shout(ctx) {
  return { stdout: ctx.argv.join(" ").toUpperCase() + "\n" };
}

export async function cliCount(ctx) {
  const text = await ctx.stdin();
  const words = text.split(/\s+/).filter(Boolean).length;
  return { stdout: `${text.split("\n").length - 1} ${words} ${text.length}\n` };
}

export async function cliWrite(ctx) {
  const [file, ...text] = ctx.argv;
  if (!file) return { exitCode: 2, stderr: "usage: write <file> <text...>\n" };
  await wpmu.fs.write(file, text.join(" ") + "\n");
  return { stdout: "wrote " + file + "\n" };
}

// start is not needed for a shell run, but the host calls it when it loads the package
export function start() {}
