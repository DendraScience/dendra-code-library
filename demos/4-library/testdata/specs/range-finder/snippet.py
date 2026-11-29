def water_level(distance, height):
    """Water or snow level (m) from a sonic range finder mounted `height`
    meters above the ground. The sensor measures the distance (m) down to
    the surface."""
    return height - distance
