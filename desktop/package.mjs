import { execFileSync } from 'node:child_process'
import { mkdirSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'

process.chdir(import.meta.dirname)
const name = 'EHV Organizer'
const platform = execFileSync('go', ['env', 'GOOS'], { encoding: 'utf8' }).trim()
const build = (output, flags) => {
  execFileSync('go', ['build', '-tags', 'production', '-ldflags', flags, '-o', output, '.'], { stdio: 'inherit' })
}

if (platform === 'windows') {
  build(join('build', name + '.exe'), '-H windowsgui')
} else if (platform === 'darwin') {
  const app = join('build', name + '.app')
  const contents = join(app, 'Contents')
  const minimum = '13.0'
  process.env.MACOSX_DEPLOYMENT_TARGET = minimum
  // Also include the deployment target in the CGO build cache key.
  process.env.CGO_CFLAGS = (process.env.CGO_CFLAGS ?? '-O2 -g') + ' -mmacosx-version-min=' + minimum
  mkdirSync(join(contents, 'MacOS'), { recursive: true })
  build(join(contents, 'MacOS', name), '-extldflags=-mmacosx-version-min=' + minimum)
  writeFileSync(join(contents, 'Info.plist'), `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleName</key><string>${name}</string>
  <key>CFBundleExecutable</key><string>${name}</string>
  <key>CFBundleIdentifier</key><string>com.github.ulleo.ehv-organizer</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>LSMinimumSystemVersion</key><string>${minimum}</string>
  <key>NSHighResolutionCapable</key><true/>
</dict></plist>
`)
  execFileSync('codesign', ['--force', '--sign', '-', app], { stdio: 'inherit' })
} else {
  throw new Error('请在 macOS 或 Windows 上构建桌面版')
}
