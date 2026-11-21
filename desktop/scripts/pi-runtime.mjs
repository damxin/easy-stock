import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

// pi 运行时打包：npm 固定版本安装 + 捆绑构建机 node 可执行文件。
// 与 hermes/codex 运行时的契约一致：staging 内构建验证完毕后原子替换。
export const PI_AGENT_PACKAGE = '@earendil-works/pi-coding-agent';
export const PI_AGENT_VERSION = '1.6.0';

export function piCliPath(runtimeRoot) {
	return path.join(runtimeRoot, 'node_modules', '@earendil-works', 'pi-coding-agent', 'dist', 'bundle', 'cli.js');
}

export function piNodePath(runtimeRoot, platform = process.platform) {
	return platform === 'win32'
		? path.join(runtimeRoot, 'node', 'node.exe')
		: path.join(runtimeRoot, 'node', 'bin', 'node');
}

export function readPiManifest(runtimeRoot) {
	try {
		return JSON.parse(fs.readFileSync(path.join(runtimeRoot, 'pi-runtime.json'), 'utf8'));
	} catch {
		return null;
	}
}

export function validPiRuntime(runtimeRoot, platform = process.platform) {
	if (!runtimeRoot) return false;
	try {
		if (!fs.statSync(piCliPath(runtimeRoot)).isFile()) return false;
		if (!fs.statSync(piNodePath(runtimeRoot, platform)).isFile()) return false;
		return readPiManifest(runtimeRoot)?.version === PI_AGENT_VERSION;
	} catch {
		return false;
	}
}

function copyNodeRuntime(staging, platform = process.platform) {
	// 捆绑执行打包的 node 本体（npm 运行时），解析符号链接取真实文件。
	const source = fs.realpathSync(process.execPath);
	if (platform === 'win32') {
		fs.mkdirSync(path.join(staging, 'node'), { recursive: true });
		fs.copyFileSync(source, path.join(staging, 'node', 'node.exe'));
		return;
	}
	fs.mkdirSync(path.join(staging, 'node', 'bin'), { recursive: true });
	fs.copyFileSync(source, path.join(staging, 'node', 'bin', 'node'));
	fs.chmodSync(path.join(staging, 'node', 'bin', 'node'), 0o755);
}

function run(command, args, cwd, env = {}) {
	const result = spawnSync(command, args, { cwd, stdio: 'pipe', encoding: 'utf8', env: { ...process.env, ...env } });
	if (result.error) throw result.error;
	if (result.status !== 0) {
		throw new Error(`${command} ${args.join(' ')} exited with ${result.status}: ${(result.stderr || '').slice(0, 500)}`);
	}
	return result.stdout;
}

// Windows 上 spawnSync('npm') 无法解析 .cmd；与 prepare-package.mjs 的 runNpm
// 一致，经 npm_execpath 用当前 node 执行 npm CLI（脚本必须经 npm 链调用）。
function runNpm(args, cwd) {
	const npmExecPath = process.env.npm_execpath;
	if (!npmExecPath) throw new Error('npm_execpath is unavailable; run pi runtime preparation through an npm script');
	return run(process.execPath, [npmExecPath, ...args], cwd);
}

export function preparePiRuntime({ runtimeRoot, platform = process.platform }) {
	if (!runtimeRoot) throw new Error('runtimeRoot is required');
	const parent = path.dirname(path.resolve(runtimeRoot));
	fs.mkdirSync(parent, { recursive: true });
	// staging 必须与目标同卷：跨盘 rename 会 EXDEV（Windows Temp 常在 C:）。
	const staging = fs.mkdtempSync(path.join(parent, '.easy-stock-pi-build-'));
	try {
		fs.mkdirSync(staging, { recursive: true });
		fs.writeFileSync(path.join(staging, 'package.json'), JSON.stringify({
			name: 'easy-stock-pi-runtime', private: true, version: '0.0.0',
		}, null, 2));
		runNpm(['install', '--omit=dev', '--no-audit', '--no-fund', '-E', `${PI_AGENT_PACKAGE}@${PI_AGENT_VERSION}`], staging);
		copyNodeRuntime(staging, platform);
		const manifest = {
			schema_version: 1, package: PI_AGENT_PACKAGE, version: PI_AGENT_VERSION,
			node_version: process.version, target_platform: platform,
			created_at: new Date().toISOString(),
		};
		fs.writeFileSync(path.join(staging, 'pi-runtime.json'), JSON.stringify(manifest, null, 2));
		verifyPiRuntime(staging, platform);
		const previous = path.join(staging, 'previous');
		const hadPrevious = fs.existsSync(runtimeRoot);
		if (hadPrevious) fs.renameSync(runtimeRoot, previous);
		try {
			fs.renameSync(staging, runtimeRoot);
		} catch (error) {
			if (hadPrevious) fs.renameSync(previous, runtimeRoot);
			throw error;
		}
		return manifest;
	} finally {
		fs.rmSync(staging, { recursive: true, force: true, maxRetries: 3 });
	}
}

// 构建期冒烟：捆绑 node 直接跑 pi CLI 的 --version，证明可执行链完整。
export function verifyPiRuntime(runtimeRoot, platform = process.platform) {
	const output = run(piNodePath(runtimeRoot, platform), [piCliPath(runtimeRoot), '--version'], runtimeRoot, { PI_OFFLINE: '1' });
	const version = output.trim().split('\n').pop().trim();
	if (!version) throw new Error('pi runtime version check returned empty output');
	return version;
}
