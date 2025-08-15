package app.http;

import jakarta.servlet.FilterChain;
import jakarta.servlet.ServletException;
import jakarta.servlet.ServletOutputStream;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.servlet.http.HttpServletResponse;
import jakarta.servlet.http.HttpServletResponseWrapper;
import org.springframework.web.filter.OncePerRequestFilter;
import org.springframework.web.util.ContentCachingRequestWrapper;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.time.Instant;
import java.time.ZoneOffset;
import java.time.format.DateTimeFormatter;
import java.util.UUID;

public class LoggingFilter extends OncePerRequestFilter {
    private static final long BODY_LIMIT = 1L << 20; // 1 MiB
    private static final DateTimeFormatter TS_FMT = DateTimeFormatter.ofPattern("yyyy-MM-dd'T'HH:mm:ss'Z'").withZone(ZoneOffset.UTC);
    private final String service;

    public LoggingFilter(String service) {
        this.service = service;
    }

    @Override
    protected void doFilterInternal(HttpServletRequest request0, HttpServletResponse response0, FilterChain filterChain) throws ServletException, IOException {
        long start = System.nanoTime();

        ContentCachingRequestWrapper request = new ContentCachingRequestWrapper(request0);
        StatusCaptureResponseWrapper response = new StatusCaptureResponseWrapper(response0);

        String reqId = request.getHeader("X-Request-ID");
        if (reqId == null || reqId.isBlank()) {
            reqId = UUID.randomUUID().toString();
        }
        request.setAttribute(RequestKeys.REQ_ID, reqId);
        response.setHeader("X-Request-ID", reqId);

        // Quick Content-Length check
        String cl = request.getHeader("Content-Length");
        if (cl != null) {
            try {
                long len = Long.parseLong(cl);
                if (len > BODY_LIMIT) {
                    writeErrorResponse(response, 400, "BAD_REQUEST", "request body too large");
                    // log and return
                    logAndMaybeError(request, response, start, 400, reqId, null, null, "validation_error");
                    return;
                }
            } catch (NumberFormatException ignored) {}
        }

        try {
            filterChain.doFilter(request, response);
        } catch (Exception ex) {
            // Ensure a 500 is returned
            response.setStatus(500);
            String body = "{\"ok\":false,\"code\":\"INTERNAL_ERROR\",\"message\":\"internal error\"}";
            response.setContentType("application/json");
            response.setContentLength(body.getBytes(StandardCharsets.UTF_8).length);
            ServletOutputStream out = response.getOutputStream();
            out.write(body.getBytes(StandardCharsets.UTF_8));
            out.flush();
            // will log below as 500
        }

        int status = response.getStatus();
        if (status == 0) status = 200;

        String userId = (String) request.getAttribute(RequestKeys.USER_ID);
        String action = (String) request.getAttribute(RequestKeys.ACTION);

        String msg = status >= 500 ? "internal_error" : (status == 400 ? "validation_error" : "ok");

        logAndMaybeError(request, response, start, status, reqId, userId, action, msg);
    }

    private void writeErrorResponse(HttpServletResponse response, int status, String code, String message) throws IOException {
        response.setStatus(status);
        response.setContentType("application/json");
        String body = String.format("{\"ok\":false,\"code\":\"%s\",\"message\":\"%s\"}", code, message);
        byte[] b = body.getBytes(StandardCharsets.UTF_8);
        response.setContentLength(b.length);
        response.getOutputStream().write(b);
        response.getOutputStream().flush();
    }

    private void logAndMaybeError(HttpServletRequest request, HttpServletResponse response, long start, int status, String reqId, String userId, String action, String msg) {
        long latencyMs = (System.nanoTime() - start) / 1_000_000L;
        String ts = TS_FMT.format(Instant.now());
        String userField = userId != null ? " user_id=" + userId : "";
        String actionField = action != null ? " action=" + action : "";
        String line = String.format("%s INFO %s %s %s %d %d req_id=%s%s%s msg=%s",
                ts, service, request.getMethod(), request.getRequestURI(), status, latencyMs, reqId, userField, actionField, msg);
        // INFO to stdout
        System.out.println(line);
        System.out.flush();

        if (status >= 500 && status <= 599) {
            String errLine = String.format("%s ERROR %s %s %s %d %d req_id=%s msg=%s",
                    ts, service, request.getMethod(), request.getRequestURI(), status, latencyMs, reqId, msg);
            System.err.println(errLine);
            System.err.flush();
        }
    }

    private static class StatusCaptureResponseWrapper extends HttpServletResponseWrapper {
        private int httpStatus = 0;

        public StatusCaptureResponseWrapper(HttpServletResponse response) {
            super(response);
        }

        @Override
        public void setStatus(int sc) {
            super.setStatus(sc);
            this.httpStatus = sc;
        }

        @Override
        public void sendError(int sc) throws IOException {
            super.sendError(sc);
            this.httpStatus = sc;
        }

        @Override
        public void sendError(int sc, String msg) throws IOException {
            super.sendError(sc, msg);
            this.httpStatus = sc;
        }

        @Override
        public int getStatus() {
            return this.httpStatus;
        }
    }
}
