def discharge(stage, zero_flow, stream_threshold, CrH, exponentH, CrL, exponentL):
    """Discharge from stream stage, with separate high- and low-flow rating
    curves. Above the gauge-height threshold the high-flow curve applies."""
    if stage > stream_threshold:
        return CrH * (stage - zero_flow) ** exponentH
    return CrL * (stage - zero_flow) ** exponentL
