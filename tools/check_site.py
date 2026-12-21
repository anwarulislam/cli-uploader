"""Check the static documentation as a crawler would, without running JavaScript."""
import json
import struct
from html.parser import HTMLParser
from pathlib import Path
from urllib.parse import urldefrag, urljoin, urlsplit
from xml.etree import ElementTree

root = Path(__file__).resolve().parents[1] / 'website'
base = 'https://anwar.bd/cli-uploader/'


class Page(HTMLParser):
    def __init__(self, path):
        super().__init__()
        self.ids = set()
        self.links = []
        self.meta = {}
        self.h1 = 0
        self.title = ''
        self.schema = ''
        self.capture = None
        self.feed(path.read_text(encoding='utf-8'))
        self.close()

    def handle_starttag(self, tag, attrs):
        attr = dict(attrs)
        if 'id' in attr:
            assert attr['id'] not in self.ids, attr['id']
            self.ids.add(attr['id'])
        if tag == 'a':
            self.links.append(attr['href'])
        if tag == 'h1':
            self.h1 += 1
        if tag == 'title':
            self.capture = 'title'
        if tag == 'script' and attr.get('type') == 'application/ld+json':
            self.capture = 'schema'
        if tag == 'meta' and 'content' in attr:
            self.meta[attr.get('name') or attr.get('property')] = attr['content']
        if tag == 'link' and attr.get('rel') == 'canonical':
            assert 'canonical' not in self.meta
            self.meta['canonical'] = attr['href']

    def handle_endtag(self, tag):
        if tag in ('title', 'script'):
            self.capture = None

    def handle_data(self, data):
        if self.capture:
            setattr(self, self.capture, getattr(self, self.capture) + data)


pages = {base + p.relative_to(root).as_posix().removesuffix('index.html'): Page(p)
         for p in root.rglob('index.html')}
locations = [loc.text for loc in ElementTree.parse(root / 'sitemap.xml').iterfind(
    '{http://www.sitemaps.org/schemas/sitemap/0.9}url/{http://www.sitemaps.org/schemas/sitemap/0.9}loc')]
assert sorted(locations) == sorted(pages), locations
redirects = [line.split() for line in (root / '_redirects').read_text().splitlines()
             if line.strip() and not line.lstrip().startswith('#')]
assert len({page.title for page in pages.values()}) == len(pages)
assert len({page.meta['description'] for page in pages.values()}) == len(pages)
for url, page in pages.items():
    path = urlsplit(url).path
    for alias in (path.rstrip('/'), path + 'index.html'):
        assert [alias, path, '301'] in redirects, alias
    assert page.h1 == 1 and page.title.strip() and page.meta['description'], url
    assert page.meta['canonical'] == page.meta['og:url'] == url, url
    assert 'noindex' not in page.meta.get('robots', '').lower(), url
    assert page.meta['og:site_name'] == 'cli-uploader', url
    assert page.meta['twitter:card'] == 'summary_large_image', url
    assert page.title == page.meta['og:title'] and len(page.title) <= 60, url
    assert page.meta['description'] == page.meta['og:description'] and len(page.meta['description']) <= 125, url
    for field in ('title', 'description', 'image', 'image:alt'):
        assert page.meta['twitter:' + field] == page.meta['og:' + field] != '', (url, field)
    image_url = page.meta['og:image'].split('?', 1)[0]
    assert image_url == url + 'preview.png', url
    with (root / image_url.removeprefix(base)).open('rb') as image:
        header = image.read(24)
    assert header.startswith(b'\x89PNG\r\n\x1a\n'), image_url
    dimensions = (int(page.meta['og:image:width']), int(page.meta['og:image:height']))
    assert struct.unpack('>II', header[16:24]) == dimensions == (1200, 630), image_url
    schema = json.loads(page.schema)
    if url == base:
        assert schema['url'] == url
    else:
        assert schema['itemListElement'][-1]['item'] == url
        assert url in [urljoin(base, link) for link in pages[base].links], url
    for link in page.links:
        dest, anchor = urldefrag(urljoin(url, link))
        if dest.startswith(base) and not dest.startswith(base + 'downloads/'):
            assert dest in pages, (url, link)
            assert not anchor or anchor in pages[dest].ids, (url, link)
print(f'Checked {len(pages)} canonical pages, redirects, metadata, sitemap and internal links.')
