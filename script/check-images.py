"""检查 Git 暂存内容；PR 中传入合并提交的第一父提交作为比较基线。"""

import hashlib
import os
import re
import subprocess
import sys
from pathlib import Path, PurePosixPath

FORMATS = r"(?:apng|avif|bmp|gif|heic|heif|icns|ico|jpe?g|jfif|jxl|png|psd|svgz?|tiff?|webp)"
IMAGE_FILE = re.compile(rf"\.{FORMATS}$", re.IGNORECASE)
README = re.compile(r"readme(?:\.[a-z]{2,3}(?:-[a-z0-9]+)*)?\.(?:md|markdown|mdx)", re.IGNORECASE)
# 文档里的代码示例不渲染成图片，不能把示例中的标签当作插图。
CODE = re.compile(r"^ {0,3}(`{3,}|~{3,})[^\n]*\n.*?^ {0,3}\1[ \t]*$|`[^`\n]+`", re.MULTILINE | re.DOTALL)
IMAGE_REF = re.compile(
    r"!\[|<(?:img|picture|svg|image)\b|data:image/|^\s*(?:\.\. (?:image|figure)::|image::?)"
    rf"|(?:\]\(|^\s*\[[^\]\n]+\]:|href=|url\(|https?://)\s*[^\n)]*?\.{FORMATS}(?=[?#\s)>\"']|$)",
    re.IGNORECASE | re.MULTILINE,
)


def git(*args):
    return subprocess.check_output(["git", *args])


def local_lfs_content(pointer):
    # 不读可能被部分暂存的工作区文件，也不在 hook 中触发网络下载。
    oid = re.search(rb"^oid sha256:([0-9a-f]{64})$", pointer, re.MULTILINE)
    size = re.search(rb"^size ([0-9]+)$", pointer, re.MULTILINE)
    if not oid or not size:
        return None
    digest = oid[1].decode("ascii")
    try:
        directory = next(
            line.split(b"=", 1)[1]
            for line in git("lfs", "env").splitlines()
            if line.startswith(b"LocalMediaDir=")
        )
        obj = Path(os.fsdecode(directory)) / digest[:2] / digest[2:4] / digest
        if not directory or not obj.is_file() or obj.stat().st_size != int(size[1]):
            return None
        content = obj.read_bytes()
    except (OSError, ValueError, StopIteration, subprocess.CalledProcessError):
        return None
    return content if hashlib.sha256(content).hexdigest() == digest else None


def violation(path, binary):
    if IMAGE_FILE.search(path):
        return "禁止提交图片文件（包括 Git LFS）"
    doc = PurePosixPath(path)
    suffix = doc.suffix.lower()
    document = suffix in {".md", ".markdown", ".mdx", ".rst", ".adoc", ".html", ".htm"}
    if not document and not binary:
        return None
    content = git("cat-file", "blob", ":" + path)
    lfs = content.startswith(b"version https://git-lfs.github.com/spec/v1")
    if lfs:
        content = local_lfs_content(content)
        if content is None:
            return "无法核实暂存的 Git LFS 对象，请先恢复本地对象"
    if binary or lfs:
        # 先识别二进制内容，避免改成 README.md 等文件名后误放行。
        mime = subprocess.check_output(["file", "-b", "--mime-type", "-"], input=content)
        if mime.startswith(b"image/"):
            return "禁止提交图片文件"
    if document and not README.fullmatch(doc.name):
        text = content.decode(errors="replace")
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
