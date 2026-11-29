def rh_max(rh):
    """Relative humidity (%). Sensors can read a little over 100; report 100
    for those. Over 108 the reading is not valid."""
    if rh > 108:
        return None
    if rh > 100:
        return 100
    return rh
