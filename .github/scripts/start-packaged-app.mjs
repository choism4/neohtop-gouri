// Starts the packaged application, waits for the report of its page and fails
// when something in that report is wrong.
//
//   node .github/scripts/start-packaged-app.mjs <build report of "gouri build --json">
import { spawn } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { dirname } from 'node:path'

const { binaryPath } = JSON.parse(readFileSync(process.argv[2], 'utf8'))
const wait = (ms) => new Promise((done) => setTimeout(done, ms))

const app = spawn(binaryPath, ['--e2e-probe'], {
  cwd: dirname(binaryPath),
  stdio: ['ignore', 'pipe', 'inherit']
})
let output = ''
app.stdout.on('data', (data) => (output += data))

let report
for (let i = 0; i < 60 && !report; i++) {
  await wait(1000)
  const line = output.split('\n').slice(0, -1).find((text) => text.startsWith('E2E_REPORT='))
  if (line) report = JSON.parse(line.slice('E2E_REPORT='.length))
  else if (app.exitCode !== null) break
}
app.kill()
if (!report) {
  console.error('the page sent no report')
  process.exit(1)
}

const checks = {
  'the processes are listed': report.rows >= 5 && !report.forced,
  'the load of the computer is shown': report.hasCPU && report.hasMem,
  'all pictures are loaded': report.brokenImages === 0,
  'no error in the page': report.uncaughtJsErrors === 0 && report.consoleErrors === 0
}

const wrong = Object.entries(checks).filter(([, ok]) => !ok).map(([name]) => name)
console.log(JSON.stringify(report, null, 2))
for (const name of Object.keys(checks)) console.log(`${wrong.includes(name) ? 'WRONG' : 'ok   '} ${name}`)
process.exit(wrong.length ? 1 : 0)
