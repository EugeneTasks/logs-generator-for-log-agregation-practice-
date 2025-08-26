import asyncio
import json
import os
import sys
import time
import uuid
from datetime import datetime
from typing import Optional
# from opentelemetry import trace, metrics
# from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter
# from opentelemetry.exporter.otlp.proto.http.metric_exporter import OTLPMetricExporter
# from opentelemetry.sdk.trace import TracerProvider
# from opentelemetry.sdk.trace.export import BatchSpanProcessor
# from opentelemetry.sdk.metrics import MeterProvider
# from opentelemetry.sdk.metrics.export import PeriodicExportingMetricReader
# from opentelemetry.instrumentation.fastapi import FastAPIInstrumentor
# from opentelemetry.sdk.resources import SERVICE_NAME, Resource

from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse, Response

SERVICE_NAME = os.getenv("SERVICE_NAME", "python-service")
LISTEN_ADDR = os.getenv("LISTEN_ADDR", "0.0.0.0:8080")
BODY_LIMIT = 1 << 20  # 1 MiB

# resource = Resource(attributes={SERVICE_NAME: os.getenv("OTEL_SERVICE_NAME")})
# trace.set_tracer_provider(TracerProvider(resource=resource))
# trace.get_tracer_provider().add_span_processor(BatchSpanProcessor(OTLPSpanExporter()))

# reader = PeriodicExportingMetricReader(OTLPMetricExporter())
# metrics.set_meter_provider(MeterProvider(resource=resource, metric_readers=[reader]))

app = FastAPI()
# FastAPIInstrumentor.instrument_app(app)

# tracer = trace.get_tracer(__name__)
# meter = metrics.get_meter(__name__)
# request_counter = meter.create_counter("requests_total")

def now_ts() -> str:
    return datetime.utcnow().strftime("%Y-%m-%dT%H:%M:%SZ")

def emit_info(line: str) -> None:
    sys.stdout.write(line + "\n")
    sys.stdout.flush()

def emit_error(line: str) -> None:
    sys.stderr.write(line + "\n")
    sys.stderr.flush()

def build_log_line(level: str, service: str, method: str, path: str, status: int,
                   latency_ms: int, req_id: str, user_id: Optional[str],
                   action: Optional[str], msg: str) -> str:
    user_field = f" user_id={user_id}" if user_id else ""
    action_field = f" action={action}" if action else ""
    return f"{now_ts()} {level} {service} {method} {path} {status} {latency_ms} req_id={req_id}{user_field}{action_field} msg={msg}"

@app.middleware("http")
async def log_middleware(request: Request, call_next):
    start = time.time()
    req_id = request.headers.get("X-Request-ID") or str(uuid.uuid4())
    request.state.req_id = req_id
    request.state.user_id = None
    request.state.action = None
    request.state.msg = None

    try:
        # Read limited body in handlers; call_next will execute handler
        response: Response = await call_next(request)
    except Exception:
        latency_ms = int((time.time() - start) * 1000)
        response = JSONResponse(status_code=500, content={"ok": False, "code": "INTERNAL_ERROR", "message": "internal server error"})
        response.headers["X-Request-ID"] = req_id

        info_line = build_log_line("INFO", SERVICE_NAME, request.method, request.url.path,
                                   500, latency_ms, req_id, None, None, "internal_error")
        emit_info(info_line)
        err_line = build_log_line("ERROR", SERVICE_NAME, request.method, request.url.path,
                                  500, latency_ms, req_id, None, None, "internal_error")
        emit_error(err_line)
        return response

    if "X-Request-ID" not in response.headers:
        response.headers["X-Request-ID"] = req_id

    status_code = response.status_code
    latency_ms = int((time.time() - start) * 1000)

    msg = getattr(request.state, "msg", None)
    if not msg:
        if 500 <= status_code <= 599:
            msg = "internal_error"
        elif status_code == 400:
            msg = "validation_error"
        else:
            msg = "ok"

    user_id = getattr(request.state, "user_id", None)
    action = getattr(request.state, "action", None)

    info_line = build_log_line("INFO", SERVICE_NAME, request.method, request.url.path,
                               status_code, latency_ms, req_id, user_id, action, msg)
    emit_info(info_line)

    if 500 <= status_code <= 599:
        err_line = build_log_line("ERROR", SERVICE_NAME, request.method, request.url.path,
                                  status_code, latency_ms, req_id, None, None, msg)
        emit_error(err_line)

    return response

@app.get("/v1/health")
async def health():
    return {"status": "ok", "service": SERVICE_NAME, "ts": now_ts()}

@app.post("/v1/process")
async def process(request: Request):
    body_bytes = await request.body()
    if not body_bytes:
        request.state.msg = "validation_error"
        return JSONResponse(status_code=400, content={"ok": False, "code": "BAD_REQUEST", "message": "empty body"})

    if len(body_bytes) > BODY_LIMIT:
        request.state.msg = "validation_error"
        return JSONResponse(status_code=400, content={"ok": False, "code": "BAD_REQUEST", "message": "body too large"})

    try:
        payload = json.loads(body_bytes)
    except json.JSONDecodeError:
        request.state.msg = "validation_error"
        return JSONResponse(status_code=400, content={"ok": False, "code": "BAD_REQUEST", "message": "invalid json"})

    user_id = payload.get("user_id")
    action = payload.get("action")
    delay_ms = payload.get("delay_ms")
    extra_payload = payload.get("payload")

    if not user_id or not isinstance(user_id, str) or not action or not isinstance(action, str):
        request.state.msg = "validation_error"
        return JSONResponse(status_code=400, content={"ok": False, "code": "BAD_REQUEST", "message": "user_id and action are required"})

    if delay_ms is not None:
        try:
            delay_ms = int(delay_ms)
            if delay_ms < 0:
                raise ValueError()
        except Exception:
            request.state.msg = "validation_error"
            return JSONResponse(status_code=400, content={"ok": False, "code": "BAD_REQUEST", "message": "delay_ms must be >= 0"})

    request.state.user_id = user_id
    request.state.action = action

    req_id = getattr(request.state, "req_id", None)
    if not req_id:
        req_id = str(uuid.uuid4())
        request.state.req_id = req_id

    if delay_ms:
        await asyncio.sleep(delay_ms / 1000.0)

    resp = {"ok": True, "service": SERVICE_NAME, "request_id": req_id}
    if extra_payload is not None:
        resp["echoed"] = extra_payload

    response = JSONResponse(status_code=200, content=resp)
    response.headers["X-Request-ID"] = req_id
    return response
