def rh_max(rh):
    """Relative humidity (%), clamped at 100. Over 108 is a bad reading.

    >>> rh_max(104)
    100
    >>> rh_max(108.1) is None
    True
    """
    if rh > 108:
        return None
    if rh > 100:
        return 100
    return rh
