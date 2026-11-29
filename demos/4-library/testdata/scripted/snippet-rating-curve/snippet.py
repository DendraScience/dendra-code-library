import math

def discharge(stage, Cr, zero_flow, exponent):
    """Discharge (m3/s) from stage (m) using a rating curve."""
    if stage < zero_flow:
        return None
    return Cr * math.pow(stage - zero_flow, exponent)
