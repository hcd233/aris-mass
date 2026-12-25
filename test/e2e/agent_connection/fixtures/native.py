"""隔离的 Codex app-server / Pi RPC 进程。只处理合成会话，回环信号决定何时继续生成。"""

import json
import os
import sys
import time
from datetime import datetime, timezone
from http.client import HTTPConnection
from pathlib import Path
from uuid import uuid4

HOME = Path.home()
if os.environ.get("TEST_NATIVE") != __file__ or Path.cwd() != HOME / "project":
    raise SystemExit("只允许在隔离的 Agent 测试目录中运行")
CODEX = HOME / ".codex"
PI = HOME / ".pi" / "sessions"
CALLS = HOME / "prompts.jsonl"
FIXTURES = Path(__file__).resolve().parents[3] / "unit/client/agent/fixtures"
CX = json.loads((FIXTURES / "codex.json").read_text(encoding="utf8"))
RPC = json.loads((FIXTURES / "pi.json").read_text(encoding="utf8"))
DELTAS = ("重连时", "跳过了离线期间的消息。")
MODELS = (HOME / "models").exists()
WITHDRAW = HOME / "withdraw-high"
PARTS = json.loads(Path(__file__).with_name("parts.json").read_text(encoding="utf8"))
PI_MODELS = json.loads((FIXTURES / "pi_models.json").read_text(encoding="utf8"))["models"][0]["data"]["models"][:2]


def emit(**frame):
    print(json.dumps(frame), flush=True)


def append(path, *rows):
    with path.open("a", encoding="utf8") as f:
        for row in rows:
            f.write(json.dumps(row, ensure_ascii=False) + "\n")


def gate(stage):
    conn = HTTPConnection("127.0.0.1", int(os.environ["TEST_PORT"]), timeout=90)
    conn.request("GET", "/" + stage)
    if conn.getresponse().status != 204:
        raise RuntimeError(stage)
    conn.close()


def generate():
    for stage, part in zip(("first", "second"), DELTAS):
        yield part
        gate(stage)


def codex_parts(turn, info):
    items = PARTS["codex"]
    turn["items"][1:] = items
    emit(method="model/rerouted", params=dict(info, fromModel="native-b", toModel="native-c", reason="PRIVATE"))
    for item in items[:4]:
        start = {"type": item["type"], "id": item["id"]}
        if item["type"] == "mcpToolCall":
            start.update(tool=item["tool"], status="inProgress")
        emit(method="item/started", params=dict(info, item=start))
        if item["type"] != "mcpToolCall":
            emit(method="item/completed", params=dict(info, item=item))
    gate("first")
    for item in reversed(items[2:4]):
        emit(method="item/completed", params=dict(info, item=item))
    emit(method="item/started", params=dict(info, item=dict(items[4], text="")))
    emit(method="item/completed", params=dict(info, item=items[4]))


def codex_turn(text, answer):
    turn = CX["thread/turns/list#saved"][0]["result"]["data"][0]
    turn.update(id=uuid4().hex, startedAt=int(time.time()))
    user, assistant = turn["items"]
    user.update(id=uuid4().hex, content=[{"type": "text", "text": text}])
    assistant.update(id=uuid4().hex, text=answer)
    return turn


def write_thread(path, thread, turns):
    thread["updatedAt"] = int(time.time())
    tmp = path.with_suffix(".tmp")
    tmp.write_text(json.dumps({"thread": thread, "turns": turns}, ensure_ascii=False), encoding="utf8")
    tmp.replace(path)


def new_thread(session, cwd, name="", turns=()):
    thread = CX["thread/list#active"][0]["result"]["data"][0]
    thread.update(id=session, cwd=cwd, name=name)
    write_thread(CODEX / (session + ".json"), thread, turns)
    return thread


def codex(req, resumed):
    method, params = req["method"], req["params"]
    if method == "initialized":
        return

    def reply(**result):
        emit(id=req["id"], result=result)

    if method in ("initialize", "config/read"):
        return reply(**CX[method][-1]["result"])
    if method == "model/list":
        if not MODELS:
            return emit(id=req["id"], error={"code": -32601, "message": "Method not found"})
        assert params["includeHidden"] is False
        if not params.get("cursor"):
            return reply(**CX[method][0]["result"])
        assert params["cursor"] == "model-page"
        page = CX["model/list#next"][0]["result"]
        if resumed and WITHDRAW.exists():
            page["data"][0]["supportedReasoningEfforts"] = [{"reasoningEffort": "low"}]
        return reply(**page)
    if method == "thread/list":
        assert params["modelProviders"] == [] and params["archived"] is False
        ids = params.get("includedThreadIds")
        threads = [json.loads(p.read_text(encoding="utf8"))["thread"] for p in CODEX.glob("*.json")
                   if not ids or p.stem in ids]
        return reply(data=threads, nextCursor=None)
    if method == "thread/start":
        return reply(thread=new_thread(uuid4().hex, params["cwd"]), modelProvider="local")
    session = params["threadId"]
    if session == "!":
        return emit(id=req["id"], error=CX["thread/turns/list#invalid"][0]["error"])
    path = CODEX / (session + ".json")
    data = json.loads(path.read_text(encoding="utf8"))
    thread, turns = data["thread"], data["turns"]
    if method in ("thread/resume", "thread/read"):
        return reply(thread=thread, modelProvider="local")
    if method == "thread/turns/list":
        if params["itemsView"] == "notLoaded":
            assert params["limit"] == 1
            return reply(data=[dict(t, items=[], itemsView="notLoaded") for t in turns[:1]])
        assert params["itemsView"] == "full"
        return reply(data=turns[:params["limit"]], nextCursor=None)
    if method == "thread/name/set":
        thread["name"] = params["name"]
        write_thread(path, thread, turns)
        return reply()
    if method == "thread/archive":
        path.rename(path.with_suffix(".archived"))
        return reply()
    assert method == "turn/start"
    text = params["input"][0]["text"]
    turn = codex_turn(text, "".join(DELTAS))
    assistant = turn["items"][1]
    info = {"threadId": session, "turnId": turn["id"]}
    append(CALLS, dict(harness="codex", id=session, text=text, model=params.get("model", ""), effort=params.get("effort", "")))
    reply(turn={"id": turn["id"], "status": "inProgress"})
    if text == "并行读取":
        codex_parts(turn, info)
    else:
        emit(method="item/started", params=dict(info, item=dict(assistant, text="")))
        for part in generate():
            emit(method="item/agentMessage/delta", params=dict(info, itemId=assistant["id"], delta=part))
        emit(method="item/completed", params=dict(info, item=assistant))
    write_thread(path, thread, [turn, *turns])
    emit(method="turn/completed", params=dict(info, turn=turn))


def pi_parts(save):
    first, second_result, first_result, last = PARTS["pi"]
    emit(type="message_end", message=first)
    save("message", message=first)
    for call in first["content"]:
        if call["type"] == "toolCall":
            emit(type="tool_execution_start", toolCallId=call["id"], toolName=call["name"], args=call["arguments"])
    gate("first")
    for result in (second_result, first_result):
        emit(type="tool_execution_end", toolCallId=result["toolCallId"], toolName="read", isError=False, result=result)
        emit(type="message_end", message=result)
        save("message", message=result)
    emit(type="message_start", message=dict(last, content=[], stopReason="pending"))
    return last


def pi():
    if sys.argv[2:] == ["--version"]:
        print("1.6.1")
        return
    assert sys.argv[2:4] == ["--mode", "rpc"]
    if len(sys.argv) > 4:
        assert sys.argv[4] == "--session"
        path = Path(sys.argv[5])
        assert path.parent == PI
        entries = [json.loads(line) for line in path.read_text(encoding="utf8").splitlines()]
    else:
        path = PI / (uuid4().hex + ".jsonl")
        entries = [dict(RPC["session"][0], id=path.stem, cwd=os.getcwd())]
    state = RPC["state"][-1]["data"]
    state["messageCount"] = sum(e["type"] == "message" for e in entries)
    state["thinkingLevel"] = "off"
    for entry in entries:
        if entry["type"] == "model_change":
            state["model"] = dict(provider=entry["provider"], id=entry["modelId"])
        if entry["type"] == "thinking_level_change":
            state["thinkingLevel"] = entry["thinkingLevel"]
    changes = []
    names = [e["name"] for e in entries if e["type"] == "session_info"]
    state.update(sessionId=entries[0]["id"], sessionFile=str(path), sessionName=names[-1] if names else "")

    def save(kind, **attrs):
        if not path.exists():
            append(path, entries[0])
        parent = entries[-1]["id"] if len(entries) > 1 else None
        row = dict(attrs, id=uuid4().hex, type=kind, parentId=parent, timestamp=datetime.now(timezone.utc).isoformat())
        append(path, row)
        entries.append(row)

    for line in sys.stdin:
        req = json.loads(line)
        command = req["type"]
        reply = {"type": "response", "id": req["id"], "command": command, "success": True}
        if command == "get_state":
            emit(**reply, data=state)
        elif command == "get_available_models":
            if MODELS:
                emit(**reply, data={"models": PI_MODELS})
            else:
                emit(**dict(reply, success=False, error=f"Unknown command: {command}"))
        elif command == "get_available_thinking_levels":
            levels = ["off", "low", "medium", "high"]
            if state["model"]["provider"] == "other":
                levels.append("max")
            if len(sys.argv) > 4 and WITHDRAW.exists():
                levels.remove("high")
            emit(**reply, data={"levels": levels})
        elif command == "set_model":
            assert "persist" not in req
            state["model"] = dict(id=req["modelId"], provider=req["provider"])
            changes.append(("model_change", dict(provider=req["provider"], modelId=req["modelId"])))
            emit(**reply, data=state["model"])
        elif command == "set_thinking_level":
            assert "persist" not in req
            state["thinkingLevel"] = req["level"]
            changes.append(("thinking_level_change", dict(thinkingLevel=req["level"])))
            emit(**reply)
        elif command == "set_session_name":
            state["sessionName"] = req["name"]
            save("session_info", name=req["name"])
            emit(**reply)
        else:
            assert command == "prompt"
            text = req["message"]
            call = dict(harness="pi", id=state["sessionId"], text=text)
            if MODELS:
                call.update(model=state["model"]["id"], provider=state["model"]["provider"], effort=state["thinkingLevel"])
            append(CALLS, call)
            user, assistant = (e["message"] for e in RPC["saved"])
            user["content"] = text
            assistant["content"] = [{"type": "text", "text": "".join(DELTAS)}]
            emit(**reply, data={"disposition": "started"})
            emit(type="message_end", message=user)
            emit(type="message_start", message=dict(assistant, content=[], stopReason="pending"))
            for kind, attrs in changes:
                save(kind, **attrs)
            if text == "并行读取":
                save("message", message=user)
                assistant = pi_parts(save)
            else:
                for part in generate():
                    emit(type="message_update", assistantMessageEvent={"type": "text_delta", "delta": part, "contentIndex": 0})
                save("message", message=user)
            save("message", message=assistant)
            emit(type="message_end", message=assistant)
            emit(type="agent_end", willRetry=False, messages=[assistant])
            emit(type="agent_settled", aborted=False)


if sys.argv[1] == "seed":
    CODEX.mkdir()
    PI.mkdir(parents=True)
    CALLS.touch()
    entries = RPC["session"]
    entries[0].update(id="s01", cwd=os.getcwd())
    append(PI / "s01.jsonl", *entries)
    new_thread("s01", os.getcwd(), "原名", [codex_turn("问题", "当前回复")])
elif sys.argv[1] == "codex":
    assert sys.argv[2:] == ["app-server"]
    resumed = False
    for line in sys.stdin:
        request = json.loads(line)
        resumed = resumed or request["method"] == "thread/resume"
        codex(request, resumed)
elif sys.argv[1] == "pi":
    pi()
