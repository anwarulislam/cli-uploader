"""Build static downloads from the repository root. Never publishes files."""
from hashlib import sha256
from pathlib import Path
from subprocess import check_call, check_output
from tempfile import TemporaryDirectory
from zipfile import ZipFile, ZIP_DEFLATED
import os
import tarfile

root = Path(__file__).resolve().parents[1]
os.chdir(root)
dest = root / 'website/downloads'
dest.mkdir(exist_ok=True, parents=True)
assets = [Path('README.md'), Path('examples/cartoon.json'), Path('skills/cli-uploader/SKILL.md'),
          Path('skills/cli-uploader/agents/openai.yaml')]
checksums = []


def record(path):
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
            binary.chmod(0o755)
            notices = Path(tmp) / 'THIRD-PARTY.txt'
            notices.write_text(licenses(env), encoding='utf-8')
            files = [(binary, binary.name), (notices, notices.name)]
            files.extend((asset, asset.as_posix()) for asset in assets)
            name = f'cli-uploader-{system}-{arch}'
            if system == 'windows':
                path = dest / (name + '.zip')
                with ZipFile(path, 'w', compression=ZIP_DEFLATED) as archive:
                    for file, member in files:
                        archive.write(file, member)
            else:
                path = dest / (name + '.tar.gz')
                with tarfile.open(path, 'w:gz') as archive:
                    for file, member in files:
                        archive.add(file, arcname=f'{name}/{member}')
            record(path)
            print(path.name, flush=True)

skill = dest / 'cli-uploader-skill.zip'
with ZipFile(skill, 'w', compression=ZIP_DEFLATED) as archive:
    for asset in assets:
        if asset.parts[0] == 'skills':
            archive.write(asset, asset.relative_to('skills'))
record(skill)

(dest / 'SHA256SUMS.txt').write_text('\n'.join(checksums) + '\n')
