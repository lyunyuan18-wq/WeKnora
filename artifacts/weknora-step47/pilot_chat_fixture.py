import json
import re
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


def fixture_evidence(messages):
    if not messages:
        return None
    # The RAG pipeline puts this turn's retrieval in the system or final user
    # message. Historical citations do not establish evidence for this turn.
    for message in (messages[0], messages[-1]):
        content = message.get("content")
        if not isinstance(content, str):
            continue
        for retrieval in re.findall(r'<retrieval type="knowledge"[^>]*>(.*?)</retrieval>', content, re.S):
            for handle, passage in re.findall(r'<chunk id="(chunk://\d+)"[^>]*>(.*?)</chunk>', retrieval, re.S):
                if "ACL-EDITOR-LANTERN" not in passage:
                    continue
                amount = re.search(r"住宿(?:报销|费用)?上限为\s*(\d+)\s*元", passage)
                if amount:
                    return amount.group(1), handle
    return None


class Handler(BaseHTTPRequestHandler):
    def respond_json(self, payload):
        body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        self.respond_json({"object": "list", "data": [{"id": "pilot-acl-chat", "object": "model"}]})

    def do_POST(self):
        request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        evidence = fixture_evidence(request.get("messages", []))
        print("pilot_chat stream=%s editorial_evidence=%s" % (bool(request.get("stream")), bool(evidence)), flush=True)
        answer = "当前可访问的文档中没有住宿报销上限的依据。"
        if evidence:
            amount, handle = evidence
            answer = f'根据编辑部测试制度，住宿费用上限为 {amount} 元。<ref id="{handle}"/>'
        header = {"id": "pilot-acl-chat", "created": int(time.time()), "model": request.get("model", "pilot-acl-chat")}
        if not request.get("stream"):
            self.respond_json({
                **header, "object": "chat.completion",
                "choices": [{"index": 0, "message": {"role": "assistant", "content": answer}, "finish_reason": "stop"}],
            })
            return
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()
        for delta, reason in [({"role": "assistant", "content": answer}, None), ({}, "stop")]:
            payload = {**header, "object": "chat.completion.chunk",
                       "choices": [{"index": 0, "delta": delta, "finish_reason": reason}]}
            self.wfile.write(("data: " + json.dumps(payload, ensure_ascii=False) + "\n\n").encode("utf-8"))
        self.wfile.write(b"data: [DONE]\n\n")
        self.wfile.flush()


if __name__ == "__main__":
    ThreadingHTTPServer(("0.0.0.0", 8090), Handler).serve_forever()
