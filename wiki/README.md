# Publish this Wiki

**English** · [简体中文](Home-zh-CN)

These files are flat GitHub Wiki pages. Publish every Markdown file except this README.md to https://github.com/YatsukiRenka/IContext.wiki.git.

PowerShell commands:

~~~powershell
$source = (Resolve-Path .\wiki).Path
$publish = Join-Path (Get-Location) 'IContext.wiki.publish'
git clone https://github.com/YatsukiRenka/IContext.wiki.git $publish
Get-ChildItem -LiteralPath $source -Filter *.md -File |
  Where-Object Name -ne 'README.md' |
  Copy-Item -Destination $publish -Force
git -C $publish add --all
git -C $publish commit -m 'Update IContext Wiki'
git -C $publish push origin HEAD
~~~

Run commands from repository root. Set $source to the absolute path of wiki when running elsewhere. Review git -C $publish diff --cached before committing.

Repository uses AGPL-3.0-only. Copyright © 2026 Yatsuki Renka.
