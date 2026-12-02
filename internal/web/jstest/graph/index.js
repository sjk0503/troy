// `node --test internal/web/jstest/graph/` on Node 22 does not look inside a folder: it loads the
// folder as a module, which means this file. So this file loads every test file of the folder.
// `node --test "internal/web/jstest/graph/*.test.mjs"` runs the same tests, one process per file.
import './headline.test.mjs';
import './model.test.mjs';
import './routing.test.mjs';
import './flow-layout.test.mjs';
import './focus-layout.test.mjs';
import './fixtures.test.mjs';
import './module.test.mjs';
