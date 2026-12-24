#!/usr/bin/env python3
"""检查 Git 暂存内容；PR 中传入合并提交的第一父提交作为比较基线。"""

import os
from pathlib import PurePosixPath
import re
import subprocess
import sys


FORMATS = r"(?:apng|avif|bmp|gif|heic|heif|icns|ico|jpe?g|jfif|jxl|png|psd|svgz?|tiff?|webp)"
IMAGE_FILE = re.compile(rf"\.{FORMATS}$", re.I)
README = re.compile(r"readme(?:\.[a-z]{2,3}(?:-[a-z0-9]+)*)?\.(?:md|markdown|mdx)", re.I)
# 文档里的代码示例不渲染成图片，不能把示例中的标签当作插图。
CODE = re.compile(r"^ {0,3}(`{3,}|~{3,})[^\n]*\n.*?^ {0,3}\1[ \t]*$|`[^`\n]+`", re.M | re.S)
IMAGE_REF = re.compile(
    r"!\[|<(?:img|picture|svg|image)\b|data:image/|^\s*(?:\.\. (?:image|figure)::|image::?)"
    rf"|(?:\]\(|^\s*\[[^\]\n]+\]:|href=|url\(|https?://)\s*[^\n)]*?\.{FORMATS}(?=[?#\s)>\"']|$)",
    re.I | re.M,
)


def git(*args):
    return subprocess.check_output(["git", *args])


def violation(path, binary):
    if IMAGE_FILE.search(path):
        return "禁止提交图片文件（包括 Git LFS）"
    if binary:
        # 先识别二进制内容，避免改成 README.md 等文件名后误放行。
        mime = subprocess.check_output(
            ["file", "-b", "--mime-type", "-"], input=git("cat-file", "blob", ":" + path)
        )
        if mime.startswith(b"image/"):
            return "禁止提交图片文件"
        return None
    doc = PurePosixPath(path)
    suffix = doc.suffix.lower()
    if suffix in {".md", ".markdown", ".mdx", ".rst", ".adoc", ".html", ".htm"}:
        if README.fullmatch(doc.name):
            return None
        text = git("cat-file", "blob", ":" + path).decode(errors="replace")
        if suffix in {".md", ".markdown", ".mdx"}:
            text = CODE.sub("", text)
        if IMAGE_REF.search(text):
            return "仅 README 可引用图片，请改用文字或链接到说明文档"
    return None


# 禁用重命名检测，把改名视为删除旧路径、添加新路径；仅删除旧图不拦截。
changes = git("diff", "--cached", "--no-renames", "--diff-filter=AMT", "--numstat", "-z", *sys.argv[1:], "--")
failed = False
for entry in changes.split(b"\0"):
    if not entry:
        continue
    added, _, name = entry.split(b"\t", 2)
    path = os.fsdecode(name)
    error = violation(path, added == b"-")
    if error:
        print(f"{path}: {error}", file=sys.stderr)
        failed = True
sys.exit(int(failed))
