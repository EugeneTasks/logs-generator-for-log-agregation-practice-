package app.controller;

import app.http.RequestKeys;
import app.model.ProcessRequest;
import app.model.ProcessSuccess;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.validation.Valid;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.MediaType;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.*;

@RestController
public class ProcessController {

    @Value("${SERVICE_NAME:java-service}")
    private String serviceName;

    @PostMapping(value = "/v1/process", consumes = MediaType.APPLICATION_JSON_VALUE, produces = MediaType.APPLICATION_JSON_VALUE)
    public ResponseEntity<?> process(@Valid @RequestBody ProcessRequest reqBody, HttpServletRequest request) throws InterruptedException {
        // set attributes for logging filter
        request.setAttribute(RequestKeys.USER_ID, reqBody.getUserId());
        request.setAttribute(RequestKeys.ACTION, reqBody.getAction());

        // ensure req_id present (filter sets it earlier)
        Object rid = request.getAttribute(RequestKeys.REQ_ID);
        String reqId = rid != null ? rid.toString() : java.util.UUID.randomUUID().toString();

        // delay if requested
        if (reqBody.getDelayMs() != null && reqBody.getDelayMs() > 0) {
            Thread.sleep(reqBody.getDelayMs());
        }

        ProcessSuccess resp = new ProcessSuccess(true, serviceName, reqId, reqBody.getPayload());
        return ResponseEntity.ok().header("X-Request-ID", reqId).body(resp);
    }

    // Optional endpoint to force 500 for testing
    @PostMapping("/v1/force500")
    public ResponseEntity<?> force500() {
        throw new RuntimeException("forced");
    }
}
