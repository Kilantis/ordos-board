#!/usr/bin/env python3
"""Package a precompiled ordos-board server with its license and examples."""

import argparse
import os
from pathlib import Path
import re
import shutil
import subprocess
import tarfile
import tempfile

from licenses import generate_notices

ROOT = Path(__file__).resolve().parent.parent
PLATFORMS = ('linux-amd64', 'linux-arm64', 'darwin-arm64')


def set_value(text, key, value, *, indent=0, commented=False):
    prefix = ' ' * indent + ('# ' if commented else '')
    pattern = re.compile(r'^' + re.escape(prefix + key) + r':[^\n#]*(?P<comment>#[^\n]*)?$', re.M)
    matches = list(pattern.finditer(text))
    if len(matches) != 1:
        raise ValueError(f'reference field {key}: expected one match, found {len(matches)}')
    match = matches[0]
    comment = '  ' + match['comment'] if match['comment'] else ''
    return text[:match.start()] + ' ' * indent + key + ': ' + value + comment + text[match.end():]


def docker_config():
    text = (ROOT / 'examples/config.yaml').read_text()
    text = set_value(text, 'listen', '0.0.0.0:8443')
    text = set_value(text, 'api-url', 'https://localhost:8443')
    text = set_value(text, 'secrets-file', '/run/secrets/ordos-board.yaml', commented=True)
    return set_value(text, 'endpoint', 'http://objects:7070', indent=4)


def check_binary(path, platform, version=None):
    if not path.is_file() or not os.access(path, os.X_OK):
        raise ValueError(f'missing executable: {path}')
    info = subprocess.check_output(['go', 'version', '-m', str(path)], text=True)
    system, arch = platform.split('-')
    if f'GOOS={system}\n' not in info or f'GOARCH={arch}\n' not in info:
        raise ValueError(f'{path} was not built for {platform}')
    if not re.search(r'(?m)^\s*build\s+-tags=(?:[^\n,]+,)*ui(?:,[^\n]+)?$', info):
        raise ValueError(f'{path} has no embedded interface; build prod before packaging')
    if version is not None and not re.search(r'(?<!\S)main\.version=' + re.escape(version) + r'(?=[\s\"\']|$)', info):
        raise ValueError(f'{path} does not have build version {version}')


def package(platform, version=None):
    source = ROOT / 'build' / platform / 'ordos-board'
    actual_version = (source / 'VERSION').read_text().strip()
    if version is not None and version != actual_version:
        raise ValueError(f'expected {version}, found {actual_version} in {source}')
    if not re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9.+_-]*', actual_version):
        raise ValueError('invalid build version')
    check_binary(source / 'bin/ordos-board', platform, actual_version)
    notices = generate_notices([source / 'bin/ordos-board'], ROOT / 'ui', design_system=ROOT / 'design-system')
    examples = ROOT / 'examples'
    output = ROOT / 'build/packages'
    output.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=output) as temporary:
        stage = Path(temporary) / f'ordos-board-{platform}'
        (stage / 'bin').mkdir(parents=True)
        shutil.copy2(source / 'bin/ordos-board', stage / 'bin/ordos-board')
        shutil.copy2(ROOT / 'LICENSE', stage / 'LICENSE')
        shutil.copy2(ROOT / 'NOTICE', stage / 'NOTICE')
        (stage / 'THIRD_PARTY_NOTICES.txt').write_bytes(notices)
        shutil.copy2(ROOT / 'docs/distribution.md', stage / 'README.md')
        (stage / 'examples/docker').mkdir(parents=True)
        for name in ['config.yaml', 'secrets.yaml', 'README.md', 'docker/compose.yaml',
                     'docker/objects.env', 'docker/Dockerfile', 'docker/Dockerfile.dockerignore']:
            shutil.copy2(examples / name, stage / 'examples' / name)
        shutil.copytree(examples / 'helm', stage / 'examples/helm')
        (stage / 'examples/docker/config.yaml').write_text(docker_config())
        shutil.copy2(examples / 'secrets.yaml', stage / 'examples/docker/secrets.yaml')
        publish_archive(stage, output / f'ordos-board-{actual_version}-{platform}.tar.gz')


def publish_archive(directory, destination):
    temporary = directory.parent / (destination.name + '.tmp')
    with tarfile.open(temporary, 'w:gz') as archive:
        archive.add(directory, arcname=directory.name)
    os.replace(temporary, destination)
    print(f'Archive: {destination}')


def main():
    parser = argparse.ArgumentParser(prog='./run.sh package', description=__doc__)
    parser.add_argument('--platform', choices=PLATFORMS)
    parser.add_argument('--version')
    parser.add_argument('--examples-only', action='store_true', help='regenerate Docker configuration examples')
    args = parser.parse_args()
    if args.examples_only:
        (ROOT / 'examples/docker/config.yaml').write_text(docker_config())
        shutil.copyfile(ROOT / 'examples/secrets.yaml', ROOT / 'examples/docker/secrets.yaml')
        return
    platform = args.platform or subprocess.check_output(['go', 'env', 'GOOS', 'GOARCH'], text=True).strip().replace('\n', '-')
    if platform not in PLATFORMS:
        parser.error(f'unsupported platform: {platform}')
    package(platform, args.version)


if __name__ == '__main__':
    try:
        main()
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        raise SystemExit(str(error)) from error
