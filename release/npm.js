#!/usr/bin/env node
// Starts the program for this system, which npm installed as a package of its own.
const { spawn } = require("node:child_process");
const { existsSync } = require("node:fs");
const { constants } = require("node:os");
const { dirname, join } = require("node:path");
const { name, version, optionalDependencies } = require("./package.json");

const system = `${process.platform}-${process.arch}`;
const program = find(`${name}-${system}`);
if (program) {
  const child = spawn(program, process.argv.slice(2), { stdio: "inherit" });
  for (const signal of ["SIGHUP", "SIGINT", "SIGTERM"]) {
    process.on(signal, () => child.kill(signal)); // Twice after Ctrl+C, which does no harm.
  }
  child.on("error", (error) => fail(error.message));
  child.on("exit", (code, signal) => process.exit(code ?? 128 + constants.signals[signal]));
}

// find looks only where npm puts it. require would also search the folders above.
function find(dependency) {
  if (!(dependency in optionalDependencies)) {
    return fail(`this system (${system}) is not supported yet`);
  }
  const places = [join(__dirname, "node_modules"), dirname(__dirname)];
  const found = places.map((folder) => join(folder, dependency)).find(existsSync);
  if (!found) {
    return fail(`npm left out the package ${dependency}. Install again, with optional dependencies`);
  }
  const other = require(join(found, "package.json")).version;
  if (other !== version) {
    return fail(`this is version ${version}, but ${dependency} is version ${other}. Install ${name} again`);
  }
  return join(found, process.platform === "win32" ? `${name}.exe` : name);
}

function fail(reason) {
  console.error(`${name}: ${reason}`);
  process.exitCode = 1;
}
