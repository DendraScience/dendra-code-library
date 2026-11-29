import math

def discharge(stage, Cr, zero_flow, exponent):
    """Discharge (m3/s) from stream stage (m) using a power-law rating curve."""
    if stage < zero_flow:
        return None
    return Cr * math.pow(stage - zero_flow, exponent)
