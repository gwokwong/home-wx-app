#!/usr/bin/env python3
"""检查原生页面注册与主题约束；安装微信开发者工具时也执行原生编译。"""
from pathlib import Path
import json, re, subprocess, tempfile
root=Path(__file__).resolve().parents[1]/'miniprogram'
app=json.loads((root/'app.json').read_text())
for page in app['pages']:
    for suffix in ('.js','.json','.wxml'):
        assert (root/(page+suffix)).is_file(),f'页面缺少 {page+suffix}'
for p in root.rglob('*.json'): json.loads(p.read_text())
for p in list((root/'pages').rglob('*.wxss'))+list((root/'components').rglob('*.wxss')):
    assert not re.search(r'#[\da-fA-F]{3,8}\b|rgba?\(',p.read_text()),f'页面应使用主题变量：{p}'
compiler=Path('/Applications/wechatwebdevtools.app/Contents/Resources/app.asar.unpacked/node_modules/wcc-exec')
if (compiler/'wcc').exists():
    with tempfile.TemporaryDirectory(prefix='homeapp-check-') as tmp:
        subprocess.run([str(compiler/'wcc'),'-o',tmp+'/wxml.js',*[str(p.relative_to(root)) for p in root.rglob('*.wxml')]],cwd=root,check=True,capture_output=True)
        subprocess.run([str(compiler/'wcsc'),'-o',tmp+'/wxss.js','app.wxss',*[str(p.relative_to(root)) for p in root.rglob('*.wxss') if p.name!='app.wxss']],cwd=root,check=True,capture_output=True)
    print('原生 WXML / WXSS 编译通过')
else: print('页面注册与主题检查通过；未安装微信编译器，跳过原生编译')
