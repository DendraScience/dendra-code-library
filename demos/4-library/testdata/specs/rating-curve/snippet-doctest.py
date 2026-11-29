import math

def discharge(stage, Cr, zero_flow, exponent):
    """Discharge (m3/s) from stream stage (m) using a power-law rating curve.

    >>> discharge(3, 2, 1, 1)
    4.0
    >>> discharge(0.5, 2, 1, 1) is None
    True
    """
    if stage < zero_flow:
        return None
    return Cr * math.pow(stage - zero_flow, exponent)
