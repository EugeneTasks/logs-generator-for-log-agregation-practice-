package app.model;

import com.fasterxml.jackson.annotation.JsonProperty;

import java.util.Map;

public class ProcessSuccess {
    private boolean ok;
    private String service;

    @JsonProperty("request_id")
    private String requestId;

    private Map<String, Object> echoed;

    public ProcessSuccess() {}

    public ProcessSuccess(boolean ok, String service, String requestId, Map<String, Object> echoed) {
        this.ok = ok;
        this.service = service;
        this.requestId = requestId;
        this.echoed = echoed;
    }

    public boolean isOk() { return ok; }
    public void setOk(boolean ok) { this.ok = ok; }
    public String getService() { return service; }
    public void setService(String service) { this.service = service; }

    @JsonProperty("request_id")
    public String getRequestId() { return requestId; }
    public void setRequestId(String requestId) { this.requestId = requestId; }
    public Map<String, Object> getEchoed() { return echoed; }
    public void setEchoed(Map<String, Object> echoed) { this.echoed = echoed; }
}
