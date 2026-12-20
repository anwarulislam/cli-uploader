"""Build static downloads from the repository root. Never publishes files."""
from hashlib import sha256
from pathlib import Path
from subprocess import check_call, check_output
from tempfile import TemporaryDirectory
from zipfile import ZipFile, ZIP_DEFLATED
import os

root = Path(__file__).resolve().parents[1]
os.chdir(root)
dest = root / 'website/downloads'
dest.mkdir(exist_ok=True, parents=True)
assets = [Path('README.md'), Path('examples/cartoon.json'), Path('skills/cli-uploader/SKILL.md'),
          Path('skills/cli-uploader/agents/openai.yaml')]
checksums = []
downloads = []


def record(path):
    downloads.append(path)
    checksums.append(sha256(path.read_bytes()).hexdigest() + '  ' + path.name)


def licenses(env):
    modules = check_output(['go', 'list', '-deps', '-f',
        '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}', '.'], env=env, text=True)
    goroot = check_output(['go', 'env', 'GOROOT'], text=True).strip()
    go_license = Path(goroot) / 'LICENSE'
    notices = [('Go', go_license if go_license.exists() else go_license.parent.parent / 'LICENSE')]
    for mod in sorted(set(modules.strip().splitlines())):
        name, folder = mod.split(' ', 1)
        paths = sorted(Path(folder).glob('LICENSE*'))
        if not paths:
            raise RuntimeError(f'Check license for {name}')
        notices.extend((name, p) for p in paths if p.is_file())
    return '\n\n'.join(f'{name} / {p.name}\n{p.read_text(errors="replace")}' for name, p in notices)


check_call(['go', 'test', './...'])
with TemporaryDirectory() as tmp:
    for system in ['darwin', 'linux', 'windows']:
        for arch in ['arm64', 'amd64']:
            env = dict(os.environ, CGO_ENABLED='0', GOOS=system, GOARCH=arch)
            binary = Path(tmp) / ('cli-uploader.exe' if system == 'windows' else 'cli-uploader')
            check_call(['go', 'build', '-trimpath', '-buildvcs=false', '-ldflags=-s -w',
                        '-o', str(binary), '.'], env=env)
            path = dest / f'cli-uploader-{system}-{arch}.zip'
            with ZipFile(path, 'w', compression=ZIP_DEFLATED) as archive:
                archive.write(binary, binary.name)
                for asset in assets:
                    archive.write(asset)
                archive.writestr('THIRD-PARTY.txt', licenses(env))
            record(path)
            print(path.name, flush=True)

skill = dest / 'cli-uploader-skill.zip'
with ZipFile(skill, 'w', compression=ZIP_DEFLATED) as archive:
    for asset in assets:
        if asset.parts[0] == 'skills':
            archive.write(asset, asset.relative_to('skills'))
record(skill)

source = dest / 'cli-uploader-source.zip'
with ZipFile(source, 'w', compression=ZIP_DEFLATED) as archive:
    for item in check_output(['git', 'ls-files', '-z']).decode().split('\0'):
        if item and not item.startswith('website/downloads/'):
            archive.write(item, 'cli-uploader/' + item)
record(source)
(dest / 'SHA256SUMS.txt').write_text('\n'.join(checksums) + '\n')

# Include only versioned site files and downloads generated in this run.
site_zip = root / 'dist/cli-uploader-website.zip'
site_zip.parent.mkdir(exist_ok=True)
site_files = check_output(['git', 'ls-files', '-z', 'website']).decode().split('\0')
files = [Path(item) for item in site_files if item and not item.startswith('website/downloads/')]
files += downloads + [dest / 'SHA256SUMS.txt']
with ZipFile(site_zip, 'w', compression=ZIP_DEFLATED) as archive:
    for item in files:
        path = item.resolve().relative_to(root / 'website')
        archive.write(item, 'cli-uploader/' + path.as_posix())
print(site_zip)
