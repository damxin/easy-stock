import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { PI_AGENT_VERSION, preparePiRuntime, validPiRuntime } from './pi-runtime.mjs';

const desktopRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const runtimeRoot = path.join(desktopRoot, 'resources', 'pi-runtime');

if (validPiRuntime(runtimeRoot)) {
	console.log(`pi runtime ready: ${PI_AGENT_VERSION}`);
} else {
	const installed = fs.existsSync(path.join(runtimeRoot, 'pi-runtime.json'));
	console.log(`Preparing pi runtime ${PI_AGENT_VERSION}${installed ? ' (found outdated)' : ''}…`);
	const manifest = preparePiRuntime({ runtimeRoot });
	if (manifest.version !== PI_AGENT_VERSION) {
		throw new Error(`pi runtime prepared as ${manifest.version}; expected ${PI_AGENT_VERSION}`);
	}
	console.log(`pi runtime ready: ${manifest.version} (node ${manifest.node_version})`);
}
