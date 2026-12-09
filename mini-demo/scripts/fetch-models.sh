#!/usr/bin/env bash
# 从 8080 WeKnora 实例(models 表)导出模型配置到 models.json,供 mini-demo 复用。
# 用法:scripts/fetch-models.sh [输出文件,默认 models.json]
set -euo pipefail

CONTAINER="${MINI_WEKNORA_CONTAINER:-WeKnora-postgres}"
DB="${MINI_WEKNORA_DB:-WeKnora}"
OUT="${1:-models.json}"

Q="SELECT DISTINCT ON (type) type, name, parameters->>'base_url', parameters->>'api_key'
   FROM models
   WHERE deleted_at IS NULL AND status='active'
     AND type IN ('KnowledgeQA','Embedding','Rerank')
     AND COALESCE(parameters->>'base_url','') <> ''
   ORDER BY type,
            (COALESCE(parameters->>'api_key','') <> '') DESC,
            (parameters->>'provider' = 'siliconflow') DESC,
            created_at DESC"

rows="$(docker exec "$CONTAINER" psql -U postgres -d "$DB" -At -F'|' -c "$Q")"
if [ -z "$rows" ]; then
  echo "未从 $CONTAINER:$DB 取到模型配置" >&2
  exit 1
fi
if printf '%s' "$rows" | grep -q 'enc:v1:'; then
  echo "[warn] 检测到 enc:v1: 加密的 api_key,请设置 MINI_SYSTEM_AES_KEY 后改用 MINI_MODEL_SOURCE=weknora-db" >&2
fi

printf '%s\n' "$rows" | awk -F'|' '
BEGIN { printf "{\n" }
/^KnowledgeQA\|/ { chatb=$3; chatk=$4; chatm=$2 }
/^Embedding\|/   { embb=$3;  embk=$4;  embm=$2 }
/^Rerank\|/      { rrb=$3;   rrk=$4;   rrm=$2 }
END {
  printf "  \"chat\": {\"base_url\": \"%s\", \"api_key\": \"%s\", \"model\": \"%s\"},\n", chatb, chatk, chatm
  printf "  \"embedding\": {\"base_url\": \"%s\", \"api_key\": \"%s\", \"model\": \"%s\"},\n", embb, embk, embm
  printf "  \"rerank\": {\"base_url\": \"%s\", \"api_key\": \"%s\", \"model\": \"%s\"}\n", rrb, rrk, rrm
  printf "}\n"
}' > "$OUT"

echo "已写入 $OUT:"
cat "$OUT"
