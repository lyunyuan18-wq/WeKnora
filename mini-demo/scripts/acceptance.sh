#!/usr/bin/env bash
# 按 SPEC §13 跑验收场景。
# 注意:请求体走文件(--data-binary @file),避免 Git Bash 把命令行中文按 GBK 传给 curl。
BASE=http://localhost:18080
TMP=$(mktemp -d)

login() { curl -s -X POST $BASE/api/login -H "Content-Type: application/json" -d "{\"user_id\":\"$1\"}" | sed -E 's/.*"token":"([^"]+)".*/\1/'; }
ask() { # ask <token> <mode> <question> [business_date]
  local tok=$1 mode=$2 q=$3 bd=${4:-}
  printf '{"question":"%s","mode":"%s"' "$q" "$mode" > "$TMP/body.json"
  [ -n "$bd" ] && printf ',"business_date":"%s"' "$bd" >> "$TMP/body.json"
  printf '}' >> "$TMP/body.json"
  curl -s -X POST $BASE/api/chat -H "Authorization: Bearer $tok" -H "Content-Type: application/json" \
    --data-binary "@$TMP/body.json"
}
title() { sed -E 's/.*"answer_md":"([^"]*)".*/\1/; ' | head -c "${1:-400}"; }

TL=$(login li); TW=$(login wang); TA=$(login admin)
echo "== A2 李小:北京住宿上限是多少?"
ask "$TL" quick "北京住宿上限是多少?" | title 420
echo; echo "== A3 李小(业务日期 2025-12-28):北京住宿上限是多少?"
ask "$TL" quick "北京住宿上限是多少?" "2025-12-28" | title 420
echo; echo "== A4 李小:发票审核流程是什么?"
ask "$TL" quick "发票审核流程是什么?" | title 320
echo; echo "== A5 王芳:发票审核流程是什么?"
ask "$TW" quick "发票审核流程是什么?" | title 420
echo; echo "== A5b 王芳(维基问答):差旅住宿标准与发票审核要点"
ask "$TW" wiki "差旅住宿标准与发票审核要点" | title 420
echo; echo "== A5c 李小可见 Wiki 页:"
curl -s $BASE/api/wiki/pages -H "Authorization: Bearer $TL" | grep -o '"title":"[^"]*"'
echo "== A5d 王芳可见 Wiki 页:"
curl -s $BASE/api/wiki/pages -H "Authorization: Bearer $TW" | grep -o '"title":"[^"]*"'
echo "== A6 李小可见文档:"
curl -s $BASE/api/docs -H "Authorization: Bearer $TL" | grep -o '"title":"[^"]*"'
echo "== A6b 王芳可见文档:"
curl -s $BASE/api/docs -H "Authorization: Bearer $TW" | grep -o '"title":"[^"]*"'
rm -rf "$TMP"
