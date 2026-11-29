def discharge(stage, zero_flow, stream_threshold, CrH, exponentH, CrL, exponentL):
    """Discharge from stream stage, with separate high- and low-flow rating
    curves. Above the gauge-height threshold the high-flow curve applies.

    >>> round(discharge(3, 0.5, 2, 5, 1.5, 3, 1.2), 3)
    19.764
    >>> discharge(1.5, 0.5, 2, 5, 1.5, 3, 1.2)
    3.0
    """
    if stage > stream_threshold:
        return CrH * (stage - zero_flow) ** exponentH
    return CrL * (stage - zero_flow) ** exponentL
