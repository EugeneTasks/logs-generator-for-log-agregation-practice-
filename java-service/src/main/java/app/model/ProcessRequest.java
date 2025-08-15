package app.model;

import com.fasterxml.jackson.annotation.JsonProperty;
import jakarta.validation.constraints.Min;
import jakarta.validation.constraints.NotBlank;

import java.util.Map;

public class ProcessRequest {
    @JsonProperty("user_id")
    @NotBlank
    private String userId;

    @JsonProperty("action")
    @NotBlank
    private String action;

    @JsonProperty("payload")
    private Map<String, Object> payload;

    @JsonProperty("delay_ms")
    @Min(0)
    private Integer delayMs;

    public ProcessRequest() {}

    public String getUserId() { return userId; }
    public void setUserId(String userId) { this.userId = userId; }
    public String getAction() { return action; }
    public void setAction(String action) { this.action = action; }
    public Map<String, Object> getPayload() { return payload; }
    public void setPayload(Map<String, Object> payload) { this.payload = payload; }
    public Integer getDelayMs() { return delayMs; }
    public void setDelayMs(Integer delayMs) { this.delayMs = delayMs; }
}
