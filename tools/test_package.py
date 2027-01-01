import io
from pathlib import Path
import shutil
import tarfile
import tempfile
import unittest
from unittest.mock import patch

import package


class DistributionTests(unittest.TestCase):
    def test_docker_examples_match_references(self):
        root = package.ROOT / 'examples'
        self.assertEqual((root / 'docker/config.yaml').read_text(), package.docker_config())
        self.assertEqual((root / 'docker/secrets.yaml').read_bytes(), (root / 'secrets.yaml').read_bytes())

    def test_reject_wrong_platform_binary(self):
        with tempfile.TemporaryDirectory() as directory:
            binary = Path(directory) / 'ordos-board'
            binary.write_bytes(b'placeholder')
            binary.chmod(0o700)
            with patch('package.subprocess.check_output', return_value='build\tGOOS=darwin\nbuild\tGOARCH=arm64\nbuild\t-tags=ui\n'):
                with self.assertRaisesRegex(ValueError, 'not built for linux-amd64'):
                    package.check_binary(binary, 'linux-amd64')
                package.check_binary(binary, 'darwin-arm64')

    def test_rejects_development_binary_without_interface(self):
        with tempfile.TemporaryDirectory() as directory:
            binary = Path(directory) / 'ordos-board'
            binary.write_bytes(b'placeholder')
            binary.chmod(0o700)
            with patch('package.subprocess.check_output', return_value='build\tGOOS=linux\nbuild\tGOARCH=amd64\n'):
                with self.assertRaisesRegex(ValueError, 'no embedded interface'):
                    package.check_binary(binary, 'linux-amd64')

    def test_archive_replacement_does_not_include_old_files(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            stage = root / 'ordos-board-linux-amd64'
            stage.mkdir()
            (stage / 'old').write_text('previous release')
            destination = root / 'ordos-board.tar.gz'
            with patch('sys.stdout', new_callable=io.StringIO):
                package.publish_archive(stage, destination)
                (stage / 'old').unlink()
                (stage / 'new').write_text('next release')
                package.publish_archive(stage, destination)
            with tarfile.open(destination) as archive:
                self.assertNotIn('ordos-board-linux-amd64/old', archive.getnames())
                self.assertEqual(archive.extractfile('ordos-board-linux-amd64/new').read(), b'next release')

    def test_archive_keeps_installation_files_out(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            shutil.copytree(package.ROOT / 'examples', root / 'examples')
            (root / 'examples/docker/data').mkdir()
            (root / 'examples/docker/data/private').write_text('installation state')
            (root / 'examples/docker/.env').write_text('local settings')
            (root / 'docs').mkdir()
            (root / 'docs/distribution.md').write_text('instructions')
            (root / 'LICENSE').write_text('license')
            (root / 'NOTICE').write_text('notice')
            (root / 'design-system').mkdir()
            (root / 'design-system/SOURCE').write_text('origin: abc\ncontent: 0\n')
            source = root / 'build/linux-amd64/ordos-board'
            (source / 'bin').mkdir(parents=True)
            (source / 'VERSION').write_text('1.2.3')
            (source / 'bin/ordos-board').write_bytes(b'server')
            with patch('package.ROOT', root), patch('package.check_binary'), patch('package.generate_notices', return_value=b'dependency notices') as notices, patch('sys.stdout', new_callable=io.StringIO):
                package.package('linux-amd64')
            self.assertEqual(notices.call_args.kwargs['design_system'], root / 'design-system')
            archives = root / 'build/packages'
            self.assertEqual([p.name for p in archives.iterdir()], ['ordos-board-1.2.3-linux-amd64.tar.gz'])
            with tarfile.open(archives / 'ordos-board-1.2.3-linux-amd64.tar.gz') as archive:
                names = archive.getnames()
                self.assertIn('ordos-board-linux-amd64/bin/ordos-board', names)
                self.assertIn('ordos-board-linux-amd64/LICENSE', names)
                self.assertEqual(archive.extractfile('ordos-board-linux-amd64/NOTICE').read(), b'notice')
                self.assertEqual(archive.extractfile('ordos-board-linux-amd64/THIRD_PARTY_NOTICES.txt').read(), b'dependency notices')
                self.assertIn('ordos-board-linux-amd64/examples/docker/compose.yaml', names)
                self.assertIn('ordos-board-linux-amd64/examples/docker/objects.env', names)
                self.assertFalse(any('/data' in name or name.endswith('/.env') for name in names))

    def test_rejects_a_version_other_than_the_build(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / 'build/linux-amd64/ordos-board'
            source.mkdir(parents=True)
            (source / 'VERSION').write_text('1.2.3')
            with patch('package.ROOT', root):
                with self.assertRaisesRegex(ValueError, 'expected 2.0.0, found 1.2.3'):
                    package.package('linux-amd64', '2.0.0')


if __name__ == '__main__':
    unittest.main()
