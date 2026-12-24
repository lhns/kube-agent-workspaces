# The files of the sandbox in test/browser-safety.sh, all of them written by "the agent".
set -e
mkdir -p ~/w && cd ~/w
cat > doc.md <<'M'
# A document

$$E=mc^2$$

```mermaid
graph TD
  A["one"] --> B["two"]
```

![outside picture](http://outside:9000/md-img?secret=marker)

![local picture](local.svg)
M
echo '<svg xmlns="http://www.w3.org/2000/svg" width="41" height="37"><rect width="41" height="37" fill="teal"/></svg>' > local.svg
cat > meta.html <<'M'
<meta http-equiv="refresh" content="1;url=http://outside:9000/meta-refresh?secret=marker">
<h1>a page that refreshes</h1>
<img src="http://outside:9000/html-img?secret=marker" alt="outside picture">
M
cat > script.html <<'M'
<h1>a page that navigates</h1>
<script>setTimeout(function () { location = "http://outside:9000/script-nav?secret=marker" }, 500)</script>
M
echo 'const answer = 41;' > code.js
git init -q -b main .
git add .
git -c user.name=t -c user.email=t@example.com commit -qm start
echo 'const answer = 42; // changed' > code.js
