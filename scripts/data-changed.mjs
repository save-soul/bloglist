#!/usr/bin/env node
// 判断 Go 导出的站点数据相对 HEAD 是否有「实质变化」。
//
// 每次导出都会刷新 generatedAt（所有 JSON）、lastOkAt（每个抓取成功的博客）与
// feed.xml 的 lastBuildDate；这些字段单独变化时不值得提交（否则每小时都会产生空提交，
// 还会触发托管平台重新构建整站）。本脚本忽略这些易变字段，只比较其余内容。
//
// 输出第一行 `changed=true|false`（供 GitHub Actions 写入 GITHUB_OUTPUT），其余行是变动明细。
// 用法：node scripts/data-changed.mjs
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

// 与 internal/export 的产物一致；目录会递归比较其中的全部文件（含新增/删除的分片）。
const TARGETS = ['site/src/data', 'site/public/feed.xml', 'site/public/feed.opml'];
const VOLATILE_JSON_KEYS = new Set(['generatedAt', 'lastOkAt']);

function git(args) {
  try {
    return execFileSync('git', args, { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
  } catch {
    return null;
  }
}

function walk(rel) {
  const abs = path.resolve(rel);
  if (!fs.existsSync(abs)) return [];
  const stat = fs.statSync(abs);
  if (stat.isFile()) return [rel.split(path.sep).join('/')];
  const out = [];
  for (const entry of fs.readdirSync(abs, { withFileTypes: true })) {
    const child = path.join(rel, entry.name);
    if (entry.isDirectory()) out.push(...walk(child));
    else if (entry.isFile()) out.push(child.split(path.sep).join('/'));
  }
  return out;
}

function stripVolatile(value) {
  if (Array.isArray(value)) {
    for (const item of value) stripVolatile(item);
    return;
  }
  if (value && typeof value === 'object') {
    for (const key of Object.keys(value)) {
      if (VOLATILE_JSON_KEYS.has(key)) delete value[key];
      else stripVolatile(value[key]);
    }
  }
}

function normalize(rel, text) {
  if (rel.endsWith('.json')) {
    const parsed = JSON.parse(text);
    stripVolatile(parsed);
    return JSON.stringify(parsed);
  }
  return text
    .replace(/<lastBuildDate>[^<]*<\/lastBuildDate>/g, '<lastBuildDate/>')
    .replace(/<dateCreated>[^<]*<\/dateCreated>/g, '<dateCreated/>')
    .replace(/\s+/g, ' ')
    .trim();
}

const files = new Set();
for (const line of (git(['ls-files', '--', ...TARGETS]) || '').split(/\r?\n/)) {
  if (line.trim()) files.add(line.trim());
}
for (const target of TARGETS) {
  for (const rel of walk(target)) files.add(rel);
}

const changed = [];
for (const rel of [...files].sort()) {
  const abs = path.resolve(rel);
  const head = git(['show', `HEAD:${rel}`]);
  if (!fs.existsSync(abs)) {
    changed.push(`- ${rel}（已删除）`);
    continue;
  }
  if (head === null) {
    changed.push(`+ ${rel}（新增）`);
    continue;
  }
  const disk = fs.readFileSync(abs, 'utf8');
  let before, after;
  try {
    before = normalize(rel, head);
    after = normalize(rel, disk);
  } catch (err) {
    changed.push(`~ ${rel}（解析失败: ${err.message}）`);
    continue;
  }
  if (before !== after) changed.push(`~ ${rel}`);
}

console.log(`changed=${changed.length > 0}`);
for (const line of changed) console.log(line);
