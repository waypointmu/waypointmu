// wpmu --run examples/cli/hello.js [args...]
// Shows the entry point: ctx.argv, ctx.cwd, ctx.env, ctx.stdin(); the result is the exit code and the output.
//   wpmu --run hello.js world            -> hello, world
//   echo piped | wpmu --run hello.js     -> hello, piped (the standard input when there are no arguments)
//   wpmu --run hello.js --fail           -> exit code 3
export async function main(ctx) {
  if (ctx.argv.includes("--fail")) return { exitCode: 3, stderr: "asked to fail\n" };
  const who = ctx.argv.length ? ctx.argv.join(" ") : (await ctx.stdin()).trim() || "nobody";
  return { exitCode: 0, stdout: "hello, " + who + "\n" };
}
