package web

import (
	"os/exec"
	"testing"
)

func TestWorkspaceMediaFollowsCurrentTab(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	script := `
const fs = require('node:fs'), assert = require('node:assert/strict');
const {document, html} = require('./hui_fake_dom.js').createDOM();
const editor = html('<div><div class="editor-group-container active"><div class="editor-container"></div></div></div>');
const page = fs.readFileSync('vscode.js','utf8');
const ext = fs.readFileSync('extensions/agentflow-workspace/extension.js','utf8');
const workspaceURL = '/api/runs/run/workspace';
const show = new Function('editor','document','workspaceURL','t',
  page.slice(page.indexOf('  const mediaFile ='),page.indexOf('  async function previewFile('))+';return showWorkspaceMedia;')(editor,document,workspaceURL,zh=>zh);
const create = document.createElement.bind(document);
let lastMedia, sync;
document.createElement = tag => {
  const node=create(tag);
  if (tag==='img'||tag==='video') { lastMedia=node; node.pause=()=>{}; }
  return node;
};
const group={viewColumn:1}, folder={uri:{authority:'run'}};
const vscode={window:{tabGroups:{activeTabGroup:group,onDidChangeTabs:fn=>{sync=fn},onDidChangeTabGroups:()=>{}}},
  commands:{executeCommand:async (id,path)=>{assert.equal(id,'agentflow.showWorkspaceMedia');show(path)}}};
eval(ext.slice(ext.indexOf('function uriQuery('),ext.indexOf('function File(')));
eval(ext.slice(ext.indexOf('function watchMediaTabs('),ext.indexOf('function activate(')));
watchMediaTabs({subscriptions:[]},folder);
function open(path,viewType,query='') {
  group.activeTab={input:{viewType,uri:{scheme:'agentflow',authority:'run',path,query}}};
  sync();
}
open('/dir/a?#.PNG','imagePreview.previewEditor');
assert.equal(lastMedia.src, workspaceURL+'/file?media=1&path=dir%2Fa%3F%23.PNG');
lastMedia.onload();
assert.equal(editor.querySelector('.vscode-media img'),lastMedia);
let dl = editor.querySelector('.vscode-media .vscode-media-download');
assert.ok(dl, 'image preview must include a download link');
assert.equal(dl.href, workspaceURL+'/file?media=1&path=dir%2Fa%3F%23.PNG&download=1');
assert.equal(dl.download, 'a?#.PNG');
open('/movie.webm','vscode.videoPreview');
assert.equal(lastMedia.controls,true);
lastMedia.onloadedmetadata();
assert.equal(editor.querySelector('.vscode-media video'),lastMedia);
dl = editor.querySelector('.vscode-media .vscode-media-download');
assert.ok(dl, 'video preview must include a download link');
assert.equal(dl.href, workspaceURL+'/file?media=1&path=movie.webm&download=1');
assert.equal(dl.download, 'movie.webm');
open('/file.txt');
assert.equal(editor.querySelector('.vscode-media'),null);
open('/a.png','imagePreview.previewEditor','ref=HEAD');
assert.equal(editor.querySelector('.vscode-media'),null);
`
	if output, err := exec.Command(node, "-e", script).CombinedOutput(); err != nil {
		t.Fatalf("media preview UI: %v\n%s", err, output)
	}
}

func TestWorkspaceFSReadsMediaAsBinary(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	script := `
const fs = require('node:fs'), assert = require('node:assert/strict');
const ext = fs.readFileSync('extensions/agentflow-workspace/extension.js','utf8');
const calls = [];
const pngBytes = Uint8Array.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01]);
const vscode = {
  EventEmitter: class { constructor() { this.event = () => ({ dispose() {} }); } fire() {} },
  Disposable: class {},
  FileSystemError: {
    FileIsADirectory: u => Object.assign(new Error('dir'), { code: 'FileIsADirectory', u }),
    FileNotFound: u => Object.assign(new Error('not-found'), { code: 'FileNotFound', u }),
    NoPermissions: () => Object.assign(new Error('no-perm'), { code: 'NoPermissions' }),
    Unavailable: msg => Object.assign(new Error(msg), { code: 'Unavailable' })
  },
  workspace: { workspaceFolders: [{ uri: { query: '' } }] }
};
const fetch = async (url, opts) => {
  calls.push({ url, opts });
  if (url.includes('missing.png')) return { ok: false, status: 404, json: async () => ({ error: 'not found' }) };
  if (url.includes('large.png')) return { ok: false, status: 400, json: async () => ({ error: 'file exceeds the 1 MiB preview limit' }) };
  if (url.includes('media=1')) return { ok: true, status: 200, arrayBuffer: async () => pngBytes.buffer.slice(0) };
  return { ok: true, status: 200, json: async () => ({ content: 'hello', sha256: 'abc123' }) };
};
const AgentFlowFS = new Function('vscode', 'fetch', 'self',
  ext.slice(ext.indexOf('const FileType ='), ext.indexOf('function workspaceUri(')) + '; return AgentFlowFS;'
)(vscode, fetch, { location: { origin: 'https://ide.test' } });
(async () => {
  const provider = new AgentFlowFS('run-1');
  const bin = await provider.readFile({ path: '/shots/pic?#.PNG', query: '' });
  assert.deepEqual(Array.from(bin), Array.from(pngBytes));
  assert.equal(calls[0].url, 'https://ide.test/api/runs/run-1/workspace/file?media=1&path=shots%2Fpic%3F%23.PNG');
  assert.equal(provider._versions.has('shots/pic?#.PNG'), false);
  await assert.rejects(
    provider.writeFile({ path: '/shots/pic?#.PNG', query: '' }, pngBytes, {}),
    err => err.code === 'Unavailable'
  );

  const txt = await provider.readFile({ path: '/notes.txt', query: '' });
  assert.equal(new TextDecoder().decode(txt), 'hello');
  assert.equal(calls[1].url, 'https://ide.test/api/runs/run-1/workspace/file?path=notes.txt');
  assert.equal(provider._versions.get('notes.txt'), 'abc123');

  const hist = await provider.readFile({ path: '/shots/pic.png', query: JSON.stringify({ ref: 'HEAD' }) });
  assert.equal(new TextDecoder().decode(hist), 'hello');
  assert.equal(calls[2].url, 'https://ide.test/api/runs/run-1/workspace/file?path=shots%2Fpic.png&ref=HEAD');

  await assert.rejects(
    provider.readFile({ path: '/missing.png', query: '' }),
    err => err.code === 'FileNotFound'
  );
  await assert.rejects(
    provider.readFile({ path: '/large.png', query: '' }),
    err => err.code === 'Unavailable' && err.message.includes('1 MiB')
  );
})().catch(err => { console.error(err); process.exitCode = 1; });
`
	if output, err := exec.Command(node, "-e", script).CombinedOutput(); err != nil {
		t.Fatalf("workspace media readFile: %v\n%s", err, output)
	}
}
