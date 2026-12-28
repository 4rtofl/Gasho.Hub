// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

import { bindings, defineConfig, triggers } from "cf/config";

export default defineConfig({
	worker: {
		// gasho.4rtofl.org/hub/ から、gasho-hub のリリース（4rtofl/Gasho.Hub の GitHub Releases）を返す。README.md を参照
		name: "gasho-hub-install",
		compatibilityDate: "2026-11-01",
		entrypoint: "src/index.ts",
		workersDev: false,
		observability: {
			enabled: true,
		},
		triggers: [
			// /hub/ の外は、この Worker では受けない。gasho.4rtofl.org の DNS（proxy あり）は先に作っておく
			triggers.fetch({
				pattern: "gasho.4rtofl.org/hub/*",
				zone: "4rtofl.org",
			}),
		],
		env: {
			// リリースの置き場。置き場を変えるときは、ここと src/index.ts だけを直す
			RELEASES: bindings.text("https://github.com/4rtofl/Gasho.Hub/releases"),
		},
	},
});
