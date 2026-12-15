#!/usr/bin/env node
// Validates manifest.json and the packaged layout without needing DBX.
// Used by CI; also handy before packaging locally.

import { readFileSync, existsSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const projectRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const problems = [];

function fail(message) {
  problems.push(message);
}

function readJson(relativePath) {
  const absolute = join(projectRoot, relativePath);
  if (!existsSync(absolute)) {
    fail(`missing file: ${relativePath}`);
    return null;
  }
  try {
    return JSON.parse(readFileSync(absolute, "utf8"));
  } catch (error) {
    fail(`${relativePath} is not valid JSON: ${error.message}`);
    return null;
  }
}

const manifest = readJson("manifest.json");
const toml = existsSync(join(projectRoot, "dbx-plugin.toml"))
  ? readFileSync(join(projectRoot, "dbx-plugin.toml"), "utf8")
  : null;
const mainSource = existsSync(join(projectRoot, "backend/main.go"))
  ? readFileSync(join(projectRoot, "backend/main.go"), "utf8")
  : "";
const toolsSource = existsSync(join(projectRoot, "backend/mcptools.go"))
  ? readFileSync(join(projectRoot, "backend/mcptools.go"), "utf8")
  : "";

if (!toml) {
  fail("missing file: dbx-plugin.toml");
}

if (manifest) {
  if (manifest.manifest_version !== 1) {
    fail(`manifest_version must be 1, found ${JSON.stringify(manifest.manifest_version)}`);
  }

  for (const field of ["id", "name", "version", "publisher"]) {
    if (typeof manifest[field] !== "string" || manifest[field].length === 0) {
      fail(`manifest.${field} must be a non-empty string`);
    }
  }

  const id = String(manifest.id ?? "");
  if (id && !/^[a-z0-9._-]+$/.test(id)) {
    fail(`manifest.id may only contain lowercase letters, digits, '.', '_' and '-': ${id}`);
  }

  const version = String(manifest.version ?? "");
  if (version && !/^\d+\.\d+\.\d+/.test(version)) {
    fail(`manifest.version must be semantic (major.minor.patch): ${version}`);
  }
  const goVersion = mainSource.match(/pluginVersion\s*=\s*"([^"]+)"/)?.[1];
  if (!goVersion) {
    fail("backend/main.go must declare pluginVersion");
  } else if (version && version !== goVersion) {
    fail(`manifest.version ${version} does not match backend pluginVersion ${goVersion}`);
  }

  if (!manifest.engines || typeof manifest.engines.host_api !== "string") {
    fail("manifest.engines.host_api is required");
  }

  const dbxEngine = typeof manifest.engines?.dbx === "string" ? manifest.engines.dbx.trim() : "";
  const engineMatch = dbxEngine.match(/^>=(\d+)\.(\d+)\.(\d+)$/);
  if (!engineMatch) {
    fail(`manifest.engines.dbx must use a >=major.minor.patch range, found ${JSON.stringify(manifest.engines?.dbx)}`);
  } else {
    const minimum = engineMatch.slice(1, 4).map(Number);
    const required = [0, 6, 79];
    const comparison = minimum[0] - required[0] || minimum[1] - required[1] || minimum[2] - required[2];
    if (comparison < 0) {
      fail(`manifest.engines.dbx must be >=0.6.79 for plugin MCP external tools, found ${dbxEngine}`);
    }
  }

  const allowedPermissions = ["host.events", "host.binary", "host.workbench", "host.filesystem"];
  for (const permission of manifest.permissions ?? []) {
    if (!allowedPermissions.includes(permission) && !permission.startsWith("host.network:")) {
      fail(`unknown permission: ${permission}`);
    }
  }

  const allowedContributions = [
    "connection-provider",
    "workbench",
    "filesystem-provider",
    "context-menu",
    "result-view",
    "command",
    "menus",
    "mcp",
  ];
  const contributionIds = new Set();
  for (const contribution of manifest.contributions ?? []) {
    if (!allowedContributions.includes(contribution.type)) {
      fail(`unknown contribution type: ${contribution.type}`);
    }
    if (contributionIds.has(contribution.id)) {
      fail(`duplicate contribution id: ${contribution.id}`);
    }
    contributionIds.add(contribution.id);
  }

  for (const contribution of manifest.contributions ?? []) {
    if (contribution.type === "connection-provider") {
      if (!contribution.database_type) {
        fail(`connection-provider ${contribution.id} needs database_type`);
      }
      if (contribution.workbench && !contributionIds.has(contribution.workbench)) {
        fail(`connection-provider ${contribution.id} references unknown workbench ${contribution.workbench}`);
      }
      for (const field of contribution.fields ?? []) {
        if (!field.key || !field.label || !field.type) {
          fail(`connection-provider ${contribution.id}: each field needs key, label and type`);
        }
        if ((field.type === "select" || field.type === "radio") && !(field.options ?? []).length) {
          fail(`connection-provider ${contribution.id}: field ${field.key} needs options`);
        }
      }
    }
  }

  const extractedTools = new Set();
  for (const match of toolsSource.matchAll(/mcp\.ReadOnlyTool\(\s*"([^"]+)"/g)) {
    extractedTools.add(match[1]);
  }
  if (extractedTools.size === 0) {
    fail("could not extract any registered MCP tools from backend/mcptools.go");
  }

  const mcpContributions = (manifest.contributions ?? []).filter((item) => item.type === "mcp");
  if (mcpContributions.length > 1) {
    fail("manifest may declare at most one mcp contribution");
  }
  for (const contribution of mcpContributions) {
    if (typeof contribution.id !== "string" || !/^[a-z0-9][a-z0-9._-]*$/.test(contribution.id) || contribution.id.length > 128) {
      fail(`mcp contribution has invalid id: ${contribution.id}`);
    }
    for (const flag of ["ai_tools", "external_tools"]) {
      if (flag in contribution && typeof contribution[flag] !== "boolean") {
        fail(`mcp ${contribution.id}: ${flag} must be boolean`);
      }
    }

    const toolsetIds = new Set();
    for (const toolset of contribution.toolsets ?? []) {
      if (!toolset || typeof toolset.id !== "string" || !/^[a-z0-9][a-z0-9._-]*$/.test(toolset.id) || toolset.id.length > 64) {
        fail(`mcp ${contribution.id}: invalid toolset id ${JSON.stringify(toolset?.id)}`);
        continue;
      }
      if (toolsetIds.has(toolset.id)) {
        fail(`mcp ${contribution.id}: duplicate toolset id ${toolset.id}`);
      }
      if (typeof toolset.title !== "string" || !toolset.title.trim()) {
        fail(`mcp ${contribution.id}: toolset ${toolset.id} needs a title`);
      }
      if ("description" in toolset && (typeof toolset.description !== "string" || !toolset.description.trim())) {
        fail(`mcp ${contribution.id}: toolset ${toolset.id} description must be non-empty when present`);
      }
      toolsetIds.add(toolset.id);
    }

    const declaredTools = contribution.tools;
    if (!declaredTools || typeof declaredTools !== "object" || Array.isArray(declaredTools)) {
      fail(`mcp ${contribution.id}: tools must be an object`);
      continue;
    }
    const declaredNames = Object.keys(declaredTools);
    if (declaredNames.length > 64) {
      fail(`mcp ${contribution.id}: tools exceeds the schema limit of 64`);
    }
    for (const [toolName, declaration] of Object.entries(declaredTools)) {
      if (!declaration || typeof declaration !== "object" || Array.isArray(declaration)) {
        fail(`mcp ${contribution.id}: tool ${toolName} declaration must be an object`);
        continue;
      }
      if (declaration.toolset && !toolsetIds.has(declaration.toolset)) {
        fail(`mcp ${contribution.id}: tool ${toolName} references unknown toolset ${declaration.toolset}`);
      }
      if ("access" in declaration && !["read", "write", "full"].includes(declaration.access)) {
        fail(`mcp ${contribution.id}: tool ${toolName} has invalid access ${JSON.stringify(declaration.access)}`);
      }
      if (contribution.external_tools === true && !declaration.access) {
        fail(`mcp ${contribution.id}: external tool ${toolName} needs an access level`);
      }
    }

    for (const toolName of extractedTools) {
      if (!(toolName in declaredTools)) {
        fail(`mcp ${contribution.id}: registered tool ${toolName} is missing from manifest tools`);
      }
    }
    for (const toolName of declaredNames) {
      if (!extractedTools.has(toolName)) {
        fail(`mcp ${contribution.id}: manifest tool ${toolName} is not registered as mcp.ReadOnlyTool`);
      }
    }
  }

  // Every referenced asset must exist inside the package.
  const assets = [manifest.icon];
  for (const contribution of manifest.contributions ?? []) {
    if (contribution.icon) {
      assets.push(contribution.icon);
    }
  }
  for (const asset of assets) {
    if (!asset) {
      continue;
    }
    if (asset.startsWith("/") || asset.includes("..") || asset.includes("\\")) {
      fail(`asset path must be a plain relative path: ${asset}`);
      continue;
    }
    if (!existsSync(join(projectRoot, asset))) {
      fail(`referenced asset is missing: ${asset}`);
    }
  }

  const ui = manifest.entrypoints?.ui;
  if (!ui || !ui.root || !ui.entry) {
    fail("manifest.entrypoints.ui needs root and entry");
  } else {
    if (!ui.entry.startsWith(ui.root + "/")) {
      fail(`ui.entry must live inside ui.root (${ui.root}), found ${ui.entry}`);
    }
    if (!existsSync(join(projectRoot, ui.entry))) {
      fail(`ui.entry does not exist: ${ui.entry}`);
    }
  }

  // Directories that dbx-plugin.toml promises to package must exist.
  const includeMatch = toml?.match(/include\s*=\s*\[([^\]]*)\]/);
  if (includeMatch) {
    for (const raw of includeMatch[1].split(",")) {
      const entry = raw.trim().replace(/^"|"$/g, "");
      if (entry && !existsSync(join(projectRoot, entry))) {
        fail(`dbx-plugin.toml includes a directory that does not exist: ${entry}`);
      }
    }
  }
}

if (problems.length) {
  console.error("manifest verification failed:");
  for (const problem of problems) {
    console.error("  - " + problem);
  }
  process.exit(1);
}

console.log("manifest verification passed");
console.log(`  id      : ${manifest.id}`);
console.log(`  version : ${manifest.version}`);
console.log(`  contributions: ${(manifest.contributions ?? []).map((item) => item.type).join(", ")}`);
